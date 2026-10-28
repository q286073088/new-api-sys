package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestClearChannelAffinityCacheRequiresTarget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, query := range []string{"", "?cache_key_fp=invalid"} {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodDelete, "/api/option/channel_affinity_cache"+query, nil)

		ClearChannelAffinityCache(ctx)

		require.Equal(t, http.StatusBadRequest, recorder.Code)
	}
}
