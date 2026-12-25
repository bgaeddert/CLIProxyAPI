package api

import (
	"io"
	"net/http"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/util"
	core "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

// Decisions are native OpenRouter requests, including optional inline screen images.
// Only registered Jev models may use this route. Never select an upstream from user input.
func (s *Server) decisions(c *gin.Context) {
	if c.ContentType() != "application/json" {
		c.AbortWithStatus(http.StatusUnsupportedMediaType)
		return
	}
	data, errRead := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<20))
	if errRead != nil {
		c.AbortWithStatus(http.StatusRequestEntityTooLarge)
		return
	}
	if !ojson.ValidBytes(data) || !ojson.GetBytesNoCopy(data, "questions").IsObject() ||
		!ojson.GetBytesNoCopy(data, "state").IsArray() || ojson.GetBytesNoCopy(data, "stream").Bool() {
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "Expected non-streaming decisions with state and questions"})
		return
	}
	model := strings.TrimSpace(ojson.GetBytesNoCopy(data, "model").String())
	provider := ""
	if strings.HasPrefix(strings.TrimPrefix(model, "openrouter/"), "typesafe/jev-") {
		for _, name := range util.GetProviderName(model) {
			if name == util.OpenAICompatibleProviderKey("OpenRouter") {
				provider = name
				break
			}
		}
	}
	if provider == "" {
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "Expected a registered OpenRouter Jev model"})
		return
	}
	if s.handlers.AuthManager == nil {
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return
	}
	format := translator.FromString("openrouter-decisions")
	result, errExecute := s.handlers.AuthManager.Execute(c.Request.Context(), []string{provider},
		core.Request{Model: model, Payload: data}, core.Options{
			OriginalRequest: data, SourceFormat: format, ResponseFormat: format,
			Headers:  http.Header{"Content-Type": []string{"application/json"}},
			Metadata: map[string]any{core.RequestedModelMetadataKey: model, core.RequestPathMetadataKey: "/v1/decisions"},
		})
	if errExecute != nil {
		status, _, _ := openAICompatTranscriptionError(errExecute)
		c.AbortWithStatusJSON(status, gin.H{"error": "Upstream decision request failed"})
		return
	}
	if !ojson.ValidBytes(result.Payload) || !ojson.GetBytesNoCopy(result.Payload, "answers").IsObject() {
		c.AbortWithStatusJSON(http.StatusBadGateway, gin.H{"error": "Invalid upstream decision result"})
		return
	}
	c.Data(http.StatusOK, "application/json", result.Payload)
}
