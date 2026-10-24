package service

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

func CoverTaskActionToModelName(platform constant.TaskPlatform, action string) string {
	return strings.ToLower(string(platform)) + "_" + strings.ToLower(action)
}

// IsAdminViewer reports whether the authenticated caller may see operator-only
// task details. Dashboard handlers set "role"; token relay requests carry only
// the owner id, so the cached role is used there.
func IsAdminViewer(c *gin.Context) bool {
	if c == nil {
		return false
	}
	if value, exists := c.Get("role"); exists {
		if role, ok := value.(int); ok {
			return role >= common.RoleAdminUser
		}
	}
	userId := c.GetInt("id")
	if userId == 0 {
		return false
	}
	user, err := model.GetUserCache(userId)
	if err != nil || user == nil {
		return false
	}
	return user.Role >= common.RoleAdminUser
}

// TaskFailureMessage is the generic failure text shown to end users. The
// provider's own message stays in the task row and in admin-visible logs.
func TaskFailureMessage(lang string) string {
	if message := i18n.Translate(lang, i18n.MsgGenerateFailed); message != "" && message != i18n.MsgGenerateFailed {
		return message
	}
	return "Generation failed"
}

// TaskFailureMessageForViewer resolves the generic failure text for the
// language of the caller.
func TaskFailureMessageForViewer(c *gin.Context) string {
	return TaskFailureMessage(i18n.GetLangFromContext(c))
}

// PublicTaskErrorForViewer returns the error object the client may read. A
// provider-supplied message is replaced by the generic failure text; the
// original stays in the channel error log for operators. Local rejections
// (validation, billing, missing channel) are written by this gateway and keep
// their text.
func PublicTaskErrorForViewer(c *gin.Context, taskErr *taskdto.TaskError) *taskdto.TaskError {
	if taskErr == nil || !taskErr.Upstream {
		return taskErr
	}
	public := *taskErr
	public.Message = TaskFailureMessageForViewer(c)
	return &public
}

// PublicTaskProperties returns the task properties an ordinary user may see.
// Model mapping is an operator detail, so the upstream name is dropped.
func PublicTaskProperties(properties model.Properties) model.Properties {
	properties.UpstreamModelName = ""
	return properties
}

// PublicOpenAIVideoBody hides a provider-supplied failure object in a rendered
// OpenAI video object. Plugin renderers echo the persisted upstream snapshot,
// so the error slot can still quote the provider even though fail_reason is
// generic. Operators read the raw text from the task row and error log.
func PublicOpenAIVideoBody(body []byte, c *gin.Context) []byte {
	var payload map[string]any
	if err := common.Unmarshal(body, &payload); err != nil {
		return body
	}
	if payload["error"] == nil {
		return body
	}
	payload["error"] = map[string]any{
		"code":    "video_generation_failed",
		"message": TaskFailureMessageForViewer(c),
	}
	redacted, err := common.Marshal(payload)
	if err != nil {
		return body
	}
	return redacted
}
