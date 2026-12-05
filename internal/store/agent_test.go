package store

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func createAgentTokenForTest(t *testing.T, s *Store, id int64, expiresAt time.Time) int64 {
	t.Helper()
	tokenID, err := s.CreateAgentToken(&AgentToken{
		PresetID: id, PresetName: "preset", TokenHash: fmt.Sprintf("hash-%d-%d", id, time.Now().UnixNano()),
		ProjectName: "demo", Note: "note", CreatedBy: "admin", ExpiresAt: expiresAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	return tokenID
}

func TestAgentTokenLifecycle(t *testing.T) {
	s := openTemp(t)
	now := time.Now().UTC()
	id := createAgentTokenForTest(t, s, 1, now.Add(time.Hour))

	if _, err := s.GetAgentTokenByHash("missing"); err != ErrNotFound {
		t.Fatalf("未知 hash 应 ErrNotFound，实际 %v", err)
	}

	tokens, err := s.ListAgentTokens()
	if err != nil {
		t.Fatal(err)
	}
	if len(tokens) != 1 || tokens[0].ID != id {
		t.Fatalf("token 列表异常: %+v", tokens)
	}
	if tokens[0].TokenHash == "pgacl_at_plaintext" {
		t.Fatal("token hash 字段不应保存明文形态")
	}

	active, err := s.CountActiveAgentTokens(1, now)
	if err != nil || active != 1 {
		t.Fatalf("active token 计数=%d err=%v", active, err)
	}

	ok, err := s.ConsumeAgentToken(id, now.Add(time.Second))
	if err != nil || !ok {
		t.Fatalf("首次消费应成功 ok=%v err=%v", ok, err)
	}
	ok, err = s.ConsumeAgentToken(id, now.Add(2*time.Second))
	if err != nil || ok {
		t.Fatalf("重复消费应失败 ok=%v err=%v", ok, err)
	}
	active, _ = s.CountActiveAgentTokens(1, now)
	if active != 0 {
		t.Fatal("已消费 token 不应再计入 active")
	}
}

func TestAgentTokenExpiredAndRevokedCannotConsume(t *testing.T) {
	s := openTemp(t)
	now := time.Now().UTC()
	expiredID := createAgentTokenForTest(t, s, 1, now.Add(-time.Minute))
	ok, err := s.ConsumeAgentToken(expiredID, now)
	if err != nil || ok {
		t.Fatalf("过期 token 不应消费成功 ok=%v err=%v", ok, err)
	}

	revokedID := createAgentTokenForTest(t, s, 1, now.Add(time.Hour))
	if err := s.RevokeAgentToken(revokedID, now); err != nil {
		t.Fatal(err)
	}
	ok, err = s.ConsumeAgentToken(revokedID, now)
	if err != nil || ok {
		t.Fatalf("吊销 token 不应消费成功 ok=%v err=%v", ok, err)
	}
}

func TestAgentFeedbackLifecycle(t *testing.T) {
	s := openTemp(t)
	now := time.Now().UTC()
	tokenID := createAgentTokenForTest(t, s, 1, now.Add(time.Hour))
	fid, err := s.CreateAgentFeedback(&AgentFeedback{
		TokenID: tokenID, Requester: "devin", MissingCapability: "existing_table_grants",
		Need: "需要既有表授权", Context: "contract 标记不支持",
	})
	if err != nil {
		t.Fatal(err)
	}
	items, err := s.ListAgentFeedback(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != fid || items[0].Status != "pending" {
		t.Fatalf("feedback pending 落库异常: %+v", items)
	}

	if err := s.ResolveAgentFeedback(fid, "rejected", "暂不支持既有表", "admin", now); err != nil {
		t.Fatal(err)
	}
	items, _ = s.ListAgentFeedback(10)
	if items[0].Status != "rejected" || items[0].ResolutionReason != "暂不支持既有表" ||
		items[0].ResolvedBy != "admin" || !items[0].ResolvedAt.Valid {
		t.Fatalf("rejected 处理结果异常: %+v", items[0])
	}

	if err := s.ResolveAgentFeedback(fid, "valid", "", "admin", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	items, _ = s.ListAgentFeedback(10)
	if items[0].Status != "valid" || items[0].ResolutionReason != "" {
		t.Fatalf("valid 处理结果异常: %+v", items[0])
	}
}

func TestAgentTokenConcurrentConsumeOnlyOnce(t *testing.T) {
	s := openTemp(t)
	now := time.Now().UTC()
	id := createAgentTokenForTest(t, s, 1, now.Add(time.Hour))
	const workers = 16
	results := make(chan bool, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := s.ConsumeAgentToken(id, now.Add(time.Second))
			if err != nil {
				t.Error(err)
				results <- false
				return
			}
			results <- ok
		}()
	}
	wg.Wait()
	close(results)
	success := 0
	for ok := range results {
		if ok {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("并发消费只能成功一次，实际 %d", success)
	}
}
