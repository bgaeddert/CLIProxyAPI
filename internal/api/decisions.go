package api

import (
	"net/http"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/clienterror"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/util"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/api/handlers"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/api/handlers/openai"
	core "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

// The OpenAI protocol uses an array of questions. Jev uses named questions and state.
func (s *Server) decisions(c *gin.Context) {
	data, errRead := handlers.ReadRequestBody(c)
	if errRead != nil {
		c.JSON(clienterror.HTTPStatusFromErrorOr(errRead, http.StatusBadRequest), handlers.ErrorResponse{Error: handlers.ErrorDetail{Message: errRead.Error(), Type: "invalid_request_error"}})
		return
	}
	if !ojson.GetBytesNoCopy(data, "questions").IsObject() {
		openai.NewOpenAIAPIHandler(s.handlers).DecisionsWithBody(c, data)
		return
	}
	if c.ContentType() != "application/json" {
		c.AbortWithStatus(http.StatusUnsupportedMediaType)
		return
	}
	if len(data) > 16<<20 {
		c.AbortWithStatus(http.StatusRequestEntityTooLarge)
		return
	}
	if !ojson.ValidBytes(data) ||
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
