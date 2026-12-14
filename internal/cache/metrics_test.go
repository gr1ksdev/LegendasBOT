package cache_test

import (
	"context"
	"strings"
	"testing"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
)

func TestCacheHitMissAndRedisHookMetrics(t *testing.T) {
	_, svc := setupChatInfoTest(t)
	ctx := context.Background()
	const channelID = -100999888777

	// Miss L1+L2, depois hit L1 após gravar.
	if _, err := svc.GetChatInfo(ctx, channelID); err == nil {
		t.Fatal("esperava miss")
	}
	if err := svc.SetChatInfo(ctx, &cache.CachedChatInfo{ID: channelID, Title: "X"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetChatInfo(ctx, channelID); err != nil {
		t.Fatal(err)
	}
	svc.SetLocal("metrics-test-key", "v", 0)
	if _, found := svc.GetLocal("metrics-test-key"); !found {
		t.Fatal("esperava hit local")
	}
	if _, found := svc.GetLocal("metrics-test-absent"); found {
		t.Fatal("esperava miss local")
	}

	out := metrics.Default.Render()
	for _, want := range []string{
		`cache_requests_total{cache="chat_info",layer="l1",result="miss"}`,
		`cache_requests_total{cache="chat_info",layer="l2",result="miss"}`,
		`cache_requests_total{cache="chat_info",layer="l1",result="hit"}`,
		`cache_requests_total{cache="local",layer="l1",result="hit"}`,
		`cache_requests_total{cache="local",layer="l1",result="miss"}`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("saída sem %q", want)
		}
	}
}
