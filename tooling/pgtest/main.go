// pgtest 开发机集成测试驱动器（不进产品路径）：
// 从 Windows 凭据管理器读取 PG 超管凭据，通过本工具 API 与直接 PG 连接
// 验证 TEST_PLAN 的全部联调用例。密码永不打印。
//
// 前置：pgacl-preset 已在 PGTEST_API（默认 http://127.0.0.1:18080）运行，
// 管理员密码为 PGTEST_ADMIN_PASS（默认 integration-test-pass）。
//go:build windows

package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/danieljoos/wincred"
	_ "github.com/lib/pq"
)

var failures int
var passes int

func pass(name, detail string) {
	passes++
	fmt.Printf("  ✔ %s%s\n", name, optDetail(detail))
}

func fail(name, detail string) {
	failures++
	fmt.Printf("  ✘ %s: %s\n", name, detail)
}

func optDetail(d string) string {
	if d == "" {
		return ""
	}
	return " — " + d
}

func check(name string, cond bool, detail string) bool {
	if cond {
		pass(name, detail)
	} else {
		fail(name, detail)
	}
	return cond
}

type creds struct {
	host     string
	user     string
	password string
}

const (
	smokeDBPrefix    = "pgacl_smoke_"
	demoProjectName  = "pgtest_demo1"
	agentProjectName = "pgtest_agentdemo"
	smokeDemoDBName  = smokeDBPrefix + demoProjectName
	smokeAgentDBName = smokeDBPrefix + agentProjectName
)

// discoverCreds 按用户澄清的规则读取凭据：
// 主机=aliyun-pgsql.username，密码=同凭据 blob（Windows 凭据管理器以 UTF-16LE 存储），
// PG 用户名=postgres。失败时退回组合探测。
func discoverCreds() (*creds, error) {
	credHost, err := wincred.GetGenericCredential("aliyun-pgsql")
	if err != nil {
		return nil, fmt.Errorf("读取 aliyun-pgsql 失败: %w", err)
	}
	host := credHost.UserName
	blob := credHost.CredentialBlob

	var passwords []string
	seen := map[string]bool{}
	for enc, pw := range decodeVariants(blob) {
		if !seen[pw] && pw != "" {
			seen[pw] = true
			passwords = append(passwords, pw)
			_ = enc
		}
	}

	for _, p := range passwords {
		dsn := fmt.Sprintf("host=%s port=5432 user=postgres password=%s dbname=postgres sslmode=prefer connect_timeout=8",
			host, p)
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			continue
		}
		err = db.Ping()
		db.Close()
		if err == nil {
			fmt.Printf("  凭据连接成功：user=postgres host=%s（密码解码方式已隐藏）\n", host)
			return &creds{host: host, user: "postgres", password: p}, nil
		}
	}
	return nil, fmt.Errorf("postgres 全部密码解码均连接失败")
}

// decodeVariants 与 pgprobe 相同的编码探测。
func decodeVariants(blob []byte) map[string]string {
	out := map[string]string{}
	out["utf8"] = strings.TrimRight(string(blob), "\x00")
	if len(blob)%2 == 0 && len(blob) >= 2 {
		u16 := make([]uint16, len(blob)/2)
		asciiLike := true
		for i := 0; i < len(blob); i += 2 {
			u16[i/2] = uint16(blob[i]) | uint16(blob[i+1])<<8
		}
		s := strings.TrimRight(string(utf16.Decode(u16)), "\x00")
		for _, r := range s {
			if r > 127 {
				asciiLike = false
				break
			}
		}
		if asciiLike && s != out["utf8"] {
			out["utf16le"] = s
		}
	}
	return out
}

func oneLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

func dsnFor(c *creds, user, password, dbname string) string {
	return fmt.Sprintf("host=%s port=5432 user=%s password=%s dbname=%s sslmode=prefer connect_timeout=8",
		c.host, user, password, dbname)
}

func openPG(c *creds, user, password, dbname string) (*sql.DB, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(2 * time.Second)
		}
		db, err := sql.Open("postgres", dsnFor(c, user, password, dbname))
		if err != nil {
			lastErr = err
			continue
		}
		if err := db.Ping(); err != nil {
			db.Close()
			lastErr = err
			continue
		}
		return db, nil
	}
	return nil, lastErr
}

// ---- API 客户端 ----

type apiClient struct {
	base string
	hc   *http.Client
}

func newAPI(base, adminPass string) (*apiClient, error) {
	jar, _ := cookiejar.New(nil)
	c := &apiClient{base: base, hc: &http.Client{Jar: jar, Timeout: 60 * time.Second}}
	res, err := c.call("POST", "/api/login", map[string]string{"username": "admin", "password": adminPass})
	if err != nil {
		return nil, err
	}
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("API 登录失败 status=%d", res.StatusCode)
	}
	return c, nil
}

type apiResult struct {
	StatusCode int
	Body       json.RawMessage
}

type provisionAccount struct {
	Type     string `json:"type"`
	Label    string `json:"label"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type provisionResponse struct {
	ProjectID   int64              `json:"project_id"`
	ProjectName string             `json:"project_name"`
	DBName      string             `json:"db_name"`
	Host        string             `json:"host"`
	Port        int                `json:"port"`
	SSLMode     string             `json:"sslmode"`
	Accounts    []provisionAccount `json:"accounts"`
}

func (c *apiClient) call(method, path string, payload any) (*apiResult, error) {
	var body io.Reader
	if payload != nil {
		b, _ := json.Marshal(payload)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return &apiResult{StatusCode: 0, Body: []byte(err.Error())}, err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return &apiResult{StatusCode: res.StatusCode, Body: data}, nil
}

func (c *apiClient) callBearer(method, path, token string, payload any) (*apiResult, error) {
	var body io.Reader
	if payload != nil {
		b, _ := json.Marshal(payload)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return &apiResult{StatusCode: 0, Body: []byte(err.Error())}, err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return &apiResult{StatusCode: res.StatusCode, Body: data}, nil
}

func (r *apiResult) errString() string {
	if r == nil {
		return "<no response>"
	}
	var m map[string]any
	if json.Unmarshal(r.Body, &m) == nil {
		if e, ok := m["error"].(string); ok {
			return e
		}
	}
	return string(r.Body)
}

// ---- 快照对比（零影响验证）----

func snapshotRoles(db *sql.DB) (map[string]bool, error) {
	return snapshotCol(db, `SELECT rolname FROM pg_roles`)
}

func snapshotDBs(db *sql.DB) (map[string]bool, error) {
	return snapshotCol(db, `SELECT datname FROM pg_database`)
}

func snapshotCol(db *sql.DB, q string) (map[string]bool, error) {
	rows, err := db.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out[s] = true
	}
	return out, rows.Err()
}

func diffSet(before, after map[string]bool) (added, removed []string) {
	for k := range after {
		if !before[k] {
			added = append(added, k)
		}
	}
	for k := range before {
		if !after[k] {
			removed = append(removed, k)
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	return
}

func main() {
	fmt.Println("== pgtest 集成测试 ==")
	base := envOr("PGTEST_API", "http://127.0.0.1:18080")
	adminPass := envOr("PGTEST_ADMIN_PASS", "integration-test-pass")

	// 0. 凭据发现
	fmt.Println("[0] 凭据发现")
	var cr *creds
	var err error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			fmt.Printf("  credential connect failed, waiting before retry (%d/3)\n", attempt)
			time.Sleep(5 * time.Second)
		}
		cr, err = discoverCreds()
		if err == nil {
			break
		}
	}
	if err != nil {
		fmt.Println("致命：", err)
		os.Exit(1)
	}

	// 1. 基线快照
	fmt.Println("[1] 基线快照（联调前）")
	maint, err := openPG(cr, cr.user, cr.password, "postgres")
	if err != nil {
		fmt.Println("致命：无法连接 maintenance 库:", err)
		os.Exit(1)
	}
	dbsBefore, err := snapshotDBs(maint)
	if err != nil {
		fmt.Println("致命：快照 pg_database 失败:", err)
		os.Exit(1)
	}
	rolesBefore, err := snapshotRoles(maint)
	if err != nil {
		fmt.Println("致命：快照 pg_roles 失败:", err)
		os.Exit(1)
	}
	// postgres 库 public schema 授权基线
	var pubACLBefore string
	err = maint.QueryRow(`SELECT nspacl::text FROM pg_namespace WHERE nspname='public'`).Scan(&pubACLBefore)
	if err != nil {
		fmt.Println("注意：postgres 库 public schema ACL 读取失败（可能无权限，影响 I7 验证）:", oneLine(err.Error()))
	}
	fmt.Printf("  基线：%d 个数据库，%d 个角色\n", len(dbsBefore), len(rolesBefore))

	// 2. API 登录与预设
	fmt.Println("[2] API 登录 + 创建预设")
	api, err := newAPI(base, adminPass)
	if err != nil {
		fmt.Println("致命：", err)
		os.Exit(1)
	}
	presetName := "pgtest-smoke-aliyun"
	// 幂等：尝试创建，若重名则找到既有
	var presetID int64
	res, err := api.call("POST", "/api/presets", map[string]any{
		"name": presetName, "host": cr.host, "port": 5432, "superuser": cr.user,
		"password": cr.password, "maintenance_db": "postgres", "sslmode": "prefer", "db_prefix": smokeDBPrefix,
	})
	if err != nil {
		fmt.Println("致命：创建预设请求失败:", err)
		os.Exit(1)
	}
	if res.StatusCode == 201 {
		var p struct {
			ID int64 `json:"id"`
		}
		json.Unmarshal(res.Body, &p)
		presetID = p.ID
		pass("创建预设", fmt.Sprintf("id=%d", presetID))
	} else {
		// 可能已存在，查列表
		res2, _ := api.call("GET", "/api/presets", nil)
		var list []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		}
		json.Unmarshal(res2.Body, &list)
		for _, p := range list {
			if p.Name == presetName {
				presetID = p.ID
			}
		}
		if presetID == 0 {
			fail("创建预设", fmt.Sprintf("status=%d %s", res.StatusCode, res.errString()))
			fmt.Println("致命：无预设可用")
			os.Exit(1)
		}
		pass("预设已存在（复用）", fmt.Sprintf("id=%d", presetID))
	}

	// I2 的一部分在 newAPI 已覆盖登录；补一个错误密码负例
	bad, _ := http.Post(base+"/api/login", "application/json", strings.NewReader(`{"username":"admin","password":"wrong"}`))
	if check("I2a 错误密码拒绝", bad.StatusCode == 401, fmt.Sprintf("status=%d", bad.StatusCode)) {
	}
	bad.Body.Close()

	// 3. 测试连接
	fmt.Println("[3] 测试预设连接")
	res, err = api.call("POST", fmt.Sprintf("/api/presets/%d/test", presetID), nil)
	if err != nil || res.StatusCode != 200 {
		fail("测试连接", fmt.Sprintf("status err: %v %v", err, res))
	} else {
		var tr struct {
			OK            bool   `json:"ok"`
			ServerVersion string `json:"server_version"`
			Error         string `json:"error"`
		}
		json.Unmarshal(res.Body, &tr)
		check("测试连接", tr.OK, "PostgreSQL "+tr.ServerVersion)
		if !tr.OK {
			fmt.Println("致命：无法连接 PG，后续用例跳过。error:", tr.Error)
			os.Exit(1)
		}
	}

	// 4. 创建项目
	fmt.Println("[4] 创建项目 " + demoProjectName)
	// 幂等：若已有 active 项目则先删除
	cleanupProject(api, presetID, cr)
	res, err = api.call("POST", fmt.Sprintf("/api/presets/%d/projects", presetID), map[string]string{"name": demoProjectName})
	if err != nil || res.StatusCode != 201 {
		fail("I3 创建项目", fmt.Sprintf("err=%v status=%d body=%s", err, res.StatusCode, res.errString()))
		fmt.Println("致命：项目创建失败")
		os.Exit(1)
	}
	var created struct {
		ID     int64  `json:"id"`
		DBName string `json:"db_name"`
	}
	json.Unmarshal(res.Body, &created)
	projectID := created.ID
	pass("I3 创建项目", "db="+created.DBName)

	if !check("I3 库名带前缀", created.DBName == smokeDemoDBName, created.DBName) {
	}

	// 项目详情取账号
	res, _ = api.call("GET", fmt.Sprintf("/api/projects/%d", projectID), nil)
	var detail struct {
		Accounts []struct {
			ID       int64  `json:"id"`
			Username string `json:"username"`
			Kind     string `json:"kind"`
			Password string `json:"password"`
		} `json:"accounts"`
	}
	json.Unmarshal(res.Body, &detail)
	var adminAcc, roAcc *struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
		Kind     string `json:"kind"`
		Password string `json:"password"`
	}
	for i := range detail.Accounts {
		a := &detail.Accounts[i]
		switch a.Kind {
		case "admin":
			adminAcc = a
		case "readonly":
			roAcc = a
		}
	}
	if !check("I3 admin/readonly 账号生成", adminAcc != nil && roAcc != nil, "") {
		fmt.Println("致命：账号缺失")
		os.Exit(1)
	}

	// 5. admin 能力：建表插数
	fmt.Println("[5] I4 admin 建表插数")
	adminDB, err := openPG(cr, adminAcc.Username, adminAcc.Password, smokeDemoDBName)
	if err != nil {
		fail("I4 admin 连接", err.Error())
	} else {
		pass("I4a admin 可连接本项目库", "")
		_, err = adminDB.Exec(`CREATE TABLE t1 (id serial PRIMARY KEY, name text NOT NULL)`)
		check("I4b admin 建表 t1", err == nil, errStr(err))
		_, err = adminDB.Exec(`INSERT INTO t1(name) VALUES('hello')`)
		check("I4c admin 插入行", err == nil, errStr(err))
	}

	// 6. readonly 能力与隔离
	fmt.Println("[6] I5/I6 readonly 能力与正向隔离")
	roDB, err := openPG(cr, roAcc.Username, roAcc.Password, smokeDemoDBName)
	if err != nil {
		fail("I5 ro 连接项目库", err.Error())
	} else {
		pass("I5a ro 可连接项目库", "")
		var n int
		err = roDB.QueryRow(`SELECT COUNT(*) FROM t1`).Scan(&n)
		check("I5b ro 可读 t1", err == nil && n >= 1, errStr(err))
		_, err = roDB.Exec(`INSERT INTO t1(name) VALUES('x')`)
		check("I5c ro 写 t1 被拒", err != nil, expectErr(err))
		_, err = roDB.Exec(`CREATE TABLE evil(id int)`)
		check("I5d ro 建表被拒", err != nil, expectErr(err))
	}
	// 隔离的现实边界：PG 无 DENY 语义，实例级 PUBLIC CONNECT 是既有默认（红线禁止改动），
	// 因此项目角色可能能"连接"postgres 库；但必须无法在其中建对象、无法读敏感数据。
	// 探测用只读 has_schema_privilege / 只读恶意查询，不在其他库产生任何写操作。
	roMaint, err := openPG(cr, roAcc.Username, roAcc.Password, "postgres")
	if err != nil {
		pass("I6a ro 无法连接 postgres 库（最强隔离）", "连接被拒")
	} else {
		var canCreate bool
		err = roMaint.QueryRow(`SELECT has_schema_privilege('public','CREATE')`).Scan(&canCreate)
		check("I6a ro 在 postgres 库 public 无 CREATE", err == nil && !canCreate,
			fmt.Sprintf("canCreate=%v err=%v", canCreate, err))
		var s string
		err = roMaint.QueryRow(`SELECT rolpassword FROM pg_authid LIMIT 1`).Scan(&s)
		check("I6a2 ro 读 pg_authid 被拒", err != nil, expectErr(err))
		roMaint.Close()
	}
	adminMaint, err := openPG(cr, adminAcc.Username, adminAcc.Password, "postgres")
	if err != nil {
		pass("I6b admin 无法连接 postgres 库（最强隔离）", "连接被拒")
	} else {
		var canCreate bool
		err = adminMaint.QueryRow(`SELECT has_schema_privilege('public','CREATE')`).Scan(&canCreate)
		check("I6b admin 在 postgres 库 public 无 CREATE", err == nil && !canCreate,
			fmt.Sprintf("canCreate=%v err=%v", canCreate, err))
		adminMaint.Close()
	}

	// 7. public schema 收口核查
	fmt.Println("[7] I7 public 体系收口")
	projAsSu, err := openPG(cr, cr.user, cr.password, smokeDemoDBName)
	if err != nil {
		fail("I7 超管连项目库", err.Error())
	} else {
		var acl string
		err = projAsSu.QueryRow(`SELECT nspacl::text FROM pg_namespace WHERE nspname='public'`).Scan(&acl)
		if err != nil {
			fail("I7a 项目库 public ACL 读取", err.Error())
		} else {
			// PUBLIC 授权在 acl 中体现为不带 grantee 的条目（= 开头）。逐项检查
			check("I7a 项目库 public 无 PUBLIC 授权", !aclHasPublic(acl), acl)
		}
		projAsSu.Close()
	}
	if pubACLBefore != "" {
		var pubACLAfter string
		if err := maint.QueryRow(`SELECT nspacl::text FROM pg_namespace WHERE nspname='public'`).Scan(&pubACLAfter); err == nil {
			check("I7b postgres 库 public ACL 零变化", pubACLAfter == pubACLBefore, "")
		}
	}

	// 8. 未来表默认权限
	fmt.Println("[8] I8 未来表 ro 自动可读")
	if adminDB != nil {
		_, err = adminDB.Exec(`CREATE TABLE t2 (id serial PRIMARY KEY, v int)`)
		if err == nil {
			_, err = adminDB.Exec(`INSERT INTO t2(v) VALUES(1)`)
		}
		if err != nil {
			fail("I8 前置建表 t2", err.Error())
		} else if roDB != nil {
			var n int
			err = roDB.QueryRow(`SELECT COUNT(*) FROM t2`).Scan(&n)
			check("I8 ro 立即可读新表 t2", err == nil, errStr(err))
		}
	}

	// 9. 自定义账号矩阵
	fmt.Println("[9] I9/I10 自定义账号矩阵")
	res, err = api.call("POST", fmt.Sprintf("/api/projects/%d/accounts", projectID), map[string]string{"label": "u1"})
	if err != nil || res.StatusCode != 201 {
		fail("I9 创建自定义账号", fmt.Sprintf("%v %s", err, res.errString()))
	} else {
		var acc struct {
			ID       int64  `json:"id"`
			Username string `json:"username"`
			Password string `json:"password"`
		}
		json.Unmarshal(res.Body, &acc)
		pass("I9a 创建自定义账号", acc.Username)

		// 授权 t1 SELECT+INSERT
		res, err = api.call("PUT", fmt.Sprintf("/api/accounts/%d/grants", acc.ID), map[string]any{
			"tables": []map[string]any{
				{"table_name": "t1", "can_select": true, "can_insert": true, "can_update": false, "can_delete": false},
			},
			"defaults": map[string]bool{},
		})
		if err != nil || res.StatusCode != 200 {
			fail("I9b 保存授权矩阵", fmt.Sprintf("%v %s", err, res.errString()))
		} else {
			pass("I9b 保存授权矩阵", "")
		}

		u1DB, err := openPG(cr, acc.Username, acc.Password, smokeDemoDBName)
		if err != nil {
			fail("I9c u1 连接", err.Error())
		} else {
			var n int
			err = u1DB.QueryRow(`SELECT COUNT(*) FROM t1`).Scan(&n)
			check("I9d u1 可读 t1", err == nil, errStr(err))
			_, err = u1DB.Exec(`INSERT INTO t1(name) VALUES('by-u1')`)
			check("I9e+I10 u1 插入 t1（serial 序列连带）", err == nil, errStr(err))
			_, err = u1DB.Exec(`UPDATE t1 SET name='x' WHERE id=1`)
			check("I9f u1 改 t1 被拒", err != nil, expectErr(err))
			_, err = u1DB.Exec(`DELETE FROM t1 WHERE id=1`)
			check("I9g u1 删 t1 被拒", err != nil, expectErr(err))
			err = u1DB.QueryRow(`SELECT COUNT(*) FROM t2`).Scan(&n)
			check("I9h u1 不可见未授权 t2", err != nil, expectErr(err))

			// 11. 默认权限行
			fmt.Println("[10] I11 默认权限行")
			res, err = api.call("PUT", fmt.Sprintf("/api/accounts/%d/grants", acc.ID), map[string]any{
				"tables": []map[string]any{
					{"table_name": "t1", "can_select": true, "can_insert": true},
				},
				"defaults": map[string]bool{"can_select": true},
			})
			if err == nil && res.StatusCode == 200 {
				_, err = adminDB.Exec(`CREATE TABLE t3 (id serial PRIMARY KEY, w text)`)
				if err == nil {
					err = u1DB.QueryRow(`SELECT COUNT(*) FROM t3`).Scan(&n)
					check("I11 u1 默认可读新表 t3", err == nil, errStr(err))
				} else {
					fail("I11 前置建表 t3", errStr(err))
				}
			} else {
				fail("I11 更新默认权限", fmt.Sprintf("%v %s", err, res.errString()))
			}

			// 12. 刷新授权
			fmt.Println("[11] I12 刷新授权收敛")
			res, err = api.call("POST", fmt.Sprintf("/api/projects/%d/refresh-grants", projectID), nil)
			check("I12 刷新授权", err == nil && res.StatusCode == 200, errStr(err))

			// 改矩阵去掉 t1 INSERT → 保存后 insert 应失败
			res, err = api.call("PUT", fmt.Sprintf("/api/accounts/%d/grants", acc.ID), map[string]any{
				"tables": []map[string]any{
					{"table_name": "t1", "can_select": true, "can_insert": false},
				},
				"defaults": map[string]bool{"can_select": true},
			})
			if err == nil && res.StatusCode == 200 {
				_, err = u1DB.Exec(`INSERT INTO t1(name) VALUES('should-fail')`)
				check("I12b 收敛后 u1 插入 t1 被拒", err != nil, expectErr(err))
			}
			u1DB.Close()
		}
	}

	// 13. 边界负例
	fmt.Println("[12] I14 边界负例")
	res, _ = api.call("DELETE", "/api/projects/99999", nil)
	check("I14a 不存在项目 404", res.StatusCode == 404, fmt.Sprintf("status=%d", res.StatusCode))
	res, _ = api.call("POST", fmt.Sprintf("/api/presets/%d/projects", presetID), map[string]string{"name": "Evil-Name"})
	check("I14b 非法项目名拒绝", res.StatusCode == 400, fmt.Sprintf("status=%d", res.StatusCode))
	res, _ = api.call("POST", fmt.Sprintf("/api/presets/%d/projects", presetID), map[string]string{"name": demoProjectName})
	check("I14c 重名项目拒绝", res.StatusCode != 201, fmt.Sprintf("status=%d", res.StatusCode))

	// 13.5. agent 一次性 provisioning、自定义默认权限、feedback 与 token 状态
	fmt.Println("[12.5] I17-I20 agent provisioning/feedback/token")
	agentProjectID := int64(0)
	agentDBName := ""
	activeTokenID := int64(0)
	agentToken := ""

	contractRes, contractErr := http.Get(base + "/api/agent/contract")
	if contractErr != nil {
		fail("I17a 公开契约可访问", contractErr.Error())
	} else {
		contractBody, _ := io.ReadAll(contractRes.Body)
		contractRes.Body.Close()
		check("I17a 公开契约无需登录且不泄露内部状态", contractRes.StatusCode == 200 &&
			!strings.Contains(string(contractBody), cr.host) && !strings.Contains(string(contractBody), presetName),
			fmt.Sprintf("status=%d", contractRes.StatusCode))
	}

	res, err = api.call("POST", "/api/agent-tokens", map[string]any{
		"preset_id": presetID, "expires_in_minutes": 30, "note": "pgtest agent provisioning",
	})
	if err != nil || res.StatusCode != 201 {
		fail("I17b 创建 agent token", fmt.Sprintf("err=%v status=%d %s", err, res.StatusCode, res.errString()))
	} else {
		var tok struct {
			ID    int64  `json:"id"`
			Token string `json:"token"`
		}
		json.Unmarshal(res.Body, &tok)
		agentToken = tok.Token
		check("I17b 创建 agent token", tok.ID > 0 && strings.HasPrefix(tok.Token, "pgacl_at_"), fmt.Sprintf("id=%d", tok.ID))
	}

	if agentToken != "" {
		provisionPayload := map[string]any{
			"project_name": agentProjectName,
			"requester":    "pgtest",
			"reason":       "integration validation",
			"access_request": map[string]any{
				"admin":    true,
				"readonly": false,
				"custom_accounts": []map[string]any{
					{"label": "app", "default_grants": map[string]bool{"select": true, "insert": true, "update": false, "delete": false}},
				},
			},
		}
		res, err = api.callBearer("POST", "/api/agent/provision", agentToken, provisionPayload)
		if err != nil || res.StatusCode != 201 {
			fail("I17c agent provisioning", fmt.Sprintf("err=%v status=%d %s", err, res.StatusCode, res.errString()))
		} else {
			var prov provisionResponse
			json.Unmarshal(res.Body, &prov)
			agentProjectID = prov.ProjectID
			agentDBName = prov.DBName
			check("I17c agent provisioning 成功", prov.ProjectID > 0 && prov.DBName == smokeAgentDBName &&
				prov.Host == cr.host && prov.Port == 5432, prov.DBName)

			var agentAdmin, agentCustom *provisionAccount
			readonlyReturned := false
			for i := range prov.Accounts {
				a := &prov.Accounts[i]
				switch a.Type {
				case "admin":
					agentAdmin = a
				case "custom":
					if a.Label == "app" {
						agentCustom = a
					}
				case "readonly":
					readonlyReturned = true
				}
			}
			check("I17d 成功响应只返回申请账号", agentAdmin != nil && agentCustom != nil && !readonlyReturned,
				fmt.Sprintf("accounts=%d", len(prov.Accounts)))

			var roExists bool
			err = maint.QueryRow(`SELECT EXISTS(SELECT 1 FROM pg_roles WHERE rolname=$1)`, agentDBName+"_ro").Scan(&roExists)
			check("I17e WebUI 管理用 readonly 角色仍创建", err == nil && roExists, errStr(err))

			if agentAdmin != nil && agentCustom != nil {
				agentAdminDB, adminErr := openPG(cr, agentAdmin.Username, agentAdmin.Password, agentDBName)
				check("I17f agent admin 可连接", adminErr == nil, errStr(adminErr))
				agentCustomDB, customErr := openPG(cr, agentCustom.Username, agentCustom.Password, agentDBName)
				check("I17g agent custom 可连接", customErr == nil, errStr(customErr))
				if adminErr == nil && customErr == nil {
					_, err = agentAdminDB.Exec(`CREATE TABLE agent_t1 (id serial PRIMARY KEY, v text)`)
					check("I18a admin 建未来表 agent_t1", err == nil, errStr(err))
					var n int
					err = agentCustomDB.QueryRow(`SELECT COUNT(*) FROM agent_t1`).Scan(&n)
					check("I18b custom 默认 SELECT 生效", err == nil, errStr(err))
					_, err = agentCustomDB.Exec(`INSERT INTO agent_t1(v) VALUES('by-agent-custom')`)
					check("I18c custom 默认 INSERT 与序列连带生效", err == nil, errStr(err))
					_, err = agentCustomDB.Exec(`UPDATE agent_t1 SET v='x' WHERE id=1`)
					check("I18d custom UPDATE 未授被拒", err != nil, expectErr(err))
					_, err = agentCustomDB.Exec(`DELETE FROM agent_t1 WHERE id=1`)
					check("I18e custom DELETE 未授被拒", err != nil, expectErr(err))
					agentCustomDB.Close()
				}
				if agentAdminDB != nil {
					agentAdminDB.Close()
				}
			}

			res, err = api.callBearer("POST", "/api/agent/provision", agentToken, provisionPayload)
			check("I17h 重复使用 token 返回 410", err == nil && res.StatusCode == 410,
				fmt.Sprintf("status=%d", res.StatusCode))

			res, err = api.call("GET", "/api/agent-tokens", nil)
			if err == nil && res.StatusCode == 200 {
				var tokens []struct {
					ID     int64  `json:"id"`
					Status string `json:"status"`
				}
				json.Unmarshal(res.Body, &tokens)
				used := false
				for _, t := range tokens {
					if t.Status == "used" {
						used = true
					}
				}
				check("I17i token 列表标记 used 且不泄露明文", used && !strings.Contains(string(res.Body), agentToken), "")
			} else {
				fail("I17i token 列表查询", fmt.Sprintf("err=%v status=%d", err, res.StatusCode))
			}

			var feedbackID int64
			res, err = api.callBearer("POST", "/api/agent/feedback", agentToken, map[string]string{
				"requester": "pgtest", "missing_capability": "existing_table_grants",
				"need": "需要为既有表申请账号", "context": "integration validation",
			})
			if err == nil && res.StatusCode == 201 {
				var fb struct {
					ID int64 `json:"id"`
				}
				json.Unmarshal(res.Body, &fb)
				feedbackID = fb.ID
			}
			check("I19a used token 可提交 feedback", err == nil && res.StatusCode == 201 && feedbackID > 0,
				fmt.Sprintf("status=%d id=%d", res.StatusCode, feedbackID))

			if feedbackID > 0 {
				path := fmt.Sprintf("/api/agent-feedback/%d/status", feedbackID)
				res, err = api.call("PUT", path, map[string]string{"status": "valid"})
				check("I19b feedback 标记 valid", err == nil && res.StatusCode == 200, fmt.Sprintf("status=%d", res.StatusCode))
			}

			var rejectFeedbackID int64
			res, err = api.callBearer("POST", "/api/agent/feedback", agentToken, map[string]string{
				"missing_capability": "bulk_matrix", "need": "需要批量授权能力",
			})
			if err == nil && res.StatusCode == 201 {
				var fb struct {
					ID int64 `json:"id"`
				}
				json.Unmarshal(res.Body, &fb)
				rejectFeedbackID = fb.ID
			}
			if rejectFeedbackID > 0 {
				path := fmt.Sprintf("/api/agent-feedback/%d/status", rejectFeedbackID)
				res, err = api.call("PUT", path, map[string]string{"status": "rejected"})
				check("I19c rejected 无理由返回 400", err == nil && res.StatusCode == 400, fmt.Sprintf("status=%d", res.StatusCode))
				res, err = api.call("PUT", path, map[string]string{"status": "rejected", "rejection_reason": "v1 范围外"})
				check("I19d rejected 有理由成功", err == nil && res.StatusCode == 200, fmt.Sprintf("status=%d", res.StatusCode))
				res, err = api.call("GET", "/api/agent-feedback", nil)
				if err == nil && res.StatusCode == 200 {
					var items []struct {
						ID              int64  `json:"id"`
						Status          string `json:"status"`
						ResolvedBy      string `json:"resolved_by"`
						ResolvedAt      string `json:"resolved_at"`
						RejectionReason string `json:"rejection_reason"`
					}
					json.Unmarshal(res.Body, &items)
					seenValid, seenRejected := false, false
					for _, item := range items {
						if item.ID == feedbackID && item.Status == "valid" && item.ResolvedBy == "admin" && item.ResolvedAt != "" {
							seenValid = true
						}
						if item.ID == rejectFeedbackID && item.Status == "rejected" && item.RejectionReason == "v1 范围外" {
							seenRejected = true
						}
					}
					check("I19e feedback 处理人/时间/理由可见", seenValid && seenRejected, "")
				}
			}
		}
	}

	// active token 也可 feedback；revoke 后 provisioning/feedback 均拒绝。
	res, err = api.call("POST", "/api/agent-tokens", map[string]any{
		"preset_id": presetID, "expires_in_minutes": 30, "note": "pgtest revoke",
	})
	var revokeToken string
	if err == nil && res.StatusCode == 201 {
		var tok struct {
			ID    int64  `json:"id"`
			Token string `json:"token"`
		}
		json.Unmarshal(res.Body, &tok)
		revokeToken = tok.Token
		res, err = api.callBearer("POST", "/api/agent/feedback", revokeToken, map[string]string{
			"missing_capability": "active_feedback", "need": "active token feedback smoke",
		})
		check("I19f active token 可提交 feedback", err == nil && res.StatusCode == 201, fmt.Sprintf("status=%d", res.StatusCode))
		res, err = api.call("POST", fmt.Sprintf("/api/agent-tokens/%d/revoke", tok.ID), nil)
		check("I20a active token 可吊销", err == nil && res.StatusCode == 200, fmt.Sprintf("status=%d", res.StatusCode))
		if revokeToken != "" {
			probe := map[string]any{"project_name": "revokedprobe", "access_request": map[string]bool{"admin": true}}
			res, err = api.callBearer("POST", "/api/agent/provision", revokeToken, probe)
			check("I20b revoked token provisioning 返回 403", err == nil && res.StatusCode == 403, fmt.Sprintf("status=%d", res.StatusCode))
			res, err = api.callBearer("POST", "/api/agent/feedback", revokeToken, map[string]string{
				"missing_capability": "x", "need": "x",
			})
			check("I20c revoked token feedback 返回 403", err == nil && res.StatusCode == 403, fmt.Sprintf("status=%d", res.StatusCode))
		}
	} else {
		fail("I20a 创建待吊销 token", fmt.Sprintf("err=%v status=%d", err, res.StatusCode))
	}

	// 保留一个 active token 到项目清理后，验证 preset 删除阻断。
	res, err = api.call("POST", "/api/agent-tokens", map[string]any{
		"preset_id": presetID, "expires_in_minutes": 30, "note": "pgtest delete preset guard",
	})
	if err == nil && res.StatusCode == 201 {
		var tok struct {
			ID int64 `json:"id"`
		}
		json.Unmarshal(res.Body, &tok)
		activeTokenID = tok.ID
	} else {
		fail("I20d 创建 preset 删除保护 token", fmt.Sprintf("err=%v status=%d", err, res.StatusCode))
	}

	// 14. 删除项目与零影响终检
	fmt.Println("[13] I13 删除项目 + 零影响终检")
	res, err = api.call("DELETE", fmt.Sprintf("/api/projects/%d", projectID), nil)
	check("I13a 删除项目", err == nil && res.StatusCode == 200, fmt.Sprintf("err=%v status=%d %s", err, res.StatusCode, res.errString()))
	if agentProjectID > 0 {
		res, err = api.call("DELETE", fmt.Sprintf("/api/projects/%d", agentProjectID), nil)
		check("I17j 删除 agent 项目", err == nil && res.StatusCode == 200, fmt.Sprintf("status=%d", res.StatusCode))
	}
	if activeTokenID > 0 {
		res, err = api.call("DELETE", fmt.Sprintf("/api/presets/%d", presetID), nil)
		check("I20d active agent token 阻断 preset 删除", err == nil && res.StatusCode == 409,
			fmt.Sprintf("status=%d", res.StatusCode))
		res, err = api.call("POST", fmt.Sprintf("/api/agent-tokens/%d/revoke", activeTokenID), nil)
		check("I20e 清理吊销保护 token", err == nil && res.StatusCode == 200, fmt.Sprintf("status=%d", res.StatusCode))
	}

	time.Sleep(500 * time.Millisecond)
	dbsAfter, _ := snapshotDBs(maint)
	rolesAfter, _ := snapshotRoles(maint)
	addedDB, removedDB := diffSet(dbsBefore, dbsAfter)
	addedRole, removedRole := diffSet(rolesBefore, rolesAfter)
	check("I13b 数据库清单回到基线", len(addedDB) == 0 && len(removedDB) == 0,
		fmt.Sprintf("added=%v removed=%v", addedDB, removedDB))
	check("I13c 角色清单回到基线", len(addedRole) == 0 && len(removedRole) == 0,
		fmt.Sprintf("added=%v removed=%v", addedRole, removedRole))

	fmt.Printf("\n== 结果：%d 通过，%d 失败 ==\n", passes, failures)
	if failures > 0 {
		os.Exit(1)
	}
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return oneLine(err.Error())
}

func expectErr(err error) string {
	if err == nil {
		return "预期失败但成功了"
	}
	return "按预期拒绝: " + oneLine(err.Error())
}

// aclHasPublic 检查 nspacl 文本中是否存在 PUBLIC 授权条目（grantee 为空即以 = 开头）。
func aclHasPublic(acl string) bool {
	// acl 形如 {xxxx=arwdDxt/owner,=r/owner}；grantee 为空的条目是 PUBLIC
	inner := strings.Trim(acl, "{}")
	if inner == "" {
		return false
	}
	for _, entry := range splitACL(inner) {
		if strings.HasPrefix(entry, "=") {
			return true
		}
	}
	return false
}

// splitACL 简化切分：pg acl 文本不含未转义逗号的常规情形
func splitACL(s string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	for _, r := range s {
		switch r {
		case '"':
			inQuote = !inQuote
			cur.WriteRune(r)
		case ',':
			if inQuote {
				cur.WriteRune(r)
			} else {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// cleanupProject 幂等清理：删除 preset 下所有 active/error 项目（仅本工具创建的）
func cleanupProject(api *apiClient, presetID int64, cr *creds) {
	res, err := api.call("GET", fmt.Sprintf("/api/presets/%d/projects", presetID), nil)
	if err != nil {
		return
	}
	var list []struct {
		ID     int64  `json:"id"`
		Status string `json:"status"`
		DBName string `json:"db_name"`
	}
	json.Unmarshal(res.Body, &list)
	for _, p := range list {
		if p.Status == "deleted" {
			continue
		}
		fmt.Printf("  清理既有项目 %s (id=%d)\n", p.DBName, p.ID)
		api.call("DELETE", fmt.Sprintf("/api/projects/%d", p.ID), nil)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
