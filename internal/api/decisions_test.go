package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/runtime/executor"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/util"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/api/handlers"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func TestJevDecisions(t *testing.T) {
	const model = "typesafe/jev-1.16"
	const clientID = "test-jev-credential"
	const result = `{"answers":{"voice":{"type":"noul","noul":0.95}}}`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v1/decisions" || r.Header.Get("Authorization") != "Bearer upstream" {
			t.Error("Wrong method, endpoint or upstream authorization")
		}
		body, errRead := io.ReadAll(r.Body)
		if errRead != nil || ojson.GetBytesNoCopy(body, "model").String() != model ||
			ojson.GetBytesNoCopy(body, "state.0").String() != "test" ||
			ojson.GetBytesNoCopy(body, "questions.voice.type").String() != "noul" {
			t.Error("Unexpected upstream request")
		}
		_, _ = io.WriteString(w, result)
	}))
	defer upstream.Close()
	reg := registry.GetGlobalRegistry()
	provider := util.OpenAICompatibleProviderKey("OpenRouter")
	reg.RegisterClient(clientID, provider, []*registry.ModelInfo{{ID: model}, {ID: "openrouter/" + model}})
	t.Cleanup(func() { reg.UnregisterClient(clientID) })
	manager := auth.NewManager(nil, nil, nil)
	manager.RegisterExecutor(executor.NewOpenAICompatExecutor(provider, &config.Config{}))
	_, errRegister := manager.Register(context.Background(), &auth.Auth{
		ID: clientID, Provider: provider, Status: auth.StatusActive,
		Attributes: map[string]string{"base_url": upstream.URL + "/api/v1", "api_key": "upstream"},
	})
	if errRegister != nil {
		t.Fatal(errRegister)
	}
	s := &Server{handlers: &handlers.BaseAPIHandler{AuthManager: manager}}
	invoke := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/v1/decisions", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.Header.Set("Authorization", "Bearer client")
		s.decisions(c)
		return w
	}
	// The upstream array protocol must reach its own validation instead of Jev.
	if w := invoke(`{"model":"other","input":"hello","questions":[]}`); w.Code != 400 || !strings.Contains(w.Body.String(), "non-empty array") {
		t.Fatalf("OpenAI decisions dispatch: HTTP %d %s", w.Code, w.Body)
	}
	for _, name := range []string{model, "openrouter/" + model} {
		w := invoke(`{"model":"` + name + `","state":["test"],"questions":{"voice":{"type":"noul"}}}`)
		if w.Code != 200 || w.Body.String() != result {
			t.Fatalf("%s: HTTP %d %s", name, w.Code, w.Body)
		}
	}
	for _, data := range []string{`{`, `{"model":"other","state":[],"questions":{}}`, `{"model":"typesafe/jev-1.16","stream":true,"questions":{},"state":[]}`} {
		if invoke(data).Code != 400 {
			t.Error("Accepted invalid request")
		}
	}
}
