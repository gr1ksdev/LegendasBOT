package telegram

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/mymmrac/telego/telegoapi"
)

type fakeCaller struct {
	resp *telegoapi.Response
	err  error
}

func (f fakeCaller) Call(_ context.Context, _ string, _ *telegoapi.RequestData) (*telegoapi.Response, error) {
	return f.resp, f.err
}

func TestMetricsCallerClassifiesErrors(t *testing.T) {
	caller := metricsCaller{next: fakeCaller{resp: &telegoapi.Response{
		Ok:    false,
		Error: &telegoapi.Error{ErrorCode: 403, Description: "Forbidden: bot was blocked by the user"},
	}}}
	resp, err := caller.Call(context.Background(), "https://api.telegram.org/botTOKEN/sendMessage", &telegoapi.RequestData{})
	if err != nil || resp == nil || resp.ErrorCode != 403 {
		t.Fatalf("resposta deveria passar intacta: resp=%v err=%v", resp, err)
	}
	out := metrics.Default.Render()
	for _, want := range []string{
		`telegram_api_requests_total{method="sendMessage",result="error"}`,
		`telegram_api_errors_total{blocked="true",class="403",source="api_caller"}`,
		`telegram_api_request_duration_seconds_count{method="sendMessage"}`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("saída sem %q", want)
		}
	}
	if strings.Contains(out, "TOKEN") {
		t.Error("token do bot não pode vazar para label")
	}
}

func TestMetricsCallerNetworkErrorAndMethodNormalization(t *testing.T) {
	caller := metricsCaller{next: fakeCaller{err: errors.New("dial timeout")}}
	_, err := caller.Call(context.Background(), "https://api.telegram.org/botTOKEN/getMe", &telegoapi.RequestData{})
	if err == nil {
		t.Fatal("erro de rede deveria propagar")
	}
	if got := apiMethodFromURL("https://x/botT/sendMessage?foo=1"); got != "other" {
		t.Errorf("método com query deveria normalizar para other, veio %q", got)
	}
	out := metrics.Default.Render()
	if !strings.Contains(out, `telegram_api_errors_total{blocked="false",class="network",source="api_caller"}`) {
		t.Errorf("erro de rede não classificado:\n%s", out)
	}
}
