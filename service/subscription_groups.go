package service

import (
	"fmt"
	"net/http"

	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

const subscriptionGroupScopeKey = "subscription_billing_group_scope"

func subscriptionRequestAllowsGroup(c *gin.Context, group string) bool {
	value, exists := c.Get(subscriptionGroupScopeKey)
	if !exists {
		return true
	}
	groups, ok := value.(model.SubscriptionAllowedGroups)
	return ok && groups.Allows(group)
}

// ValidateSubscriptionBillingGroup is the final gate before sending upstream.
// It uses the request's reservation snapshot, never a later plan configuration.
func ValidateSubscriptionBillingGroup(info *relaycommon.RelayInfo) *types.NewAPIError {
	if info.BillingSource != BillingSourceSubscription {
		return nil
	}
	if model.SubscriptionAllowedGroups(info.SubscriptionAllowedGroups).Allows(info.UsingGroup) {
		return nil
	}
	return types.NewErrorWithStatusCode(
		fmt.Errorf("订阅套餐额度不适用于当前分组: %s", info.UsingGroup),
		types.ErrorCodeAccessDenied, http.StatusForbidden,
		types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog(),
	)
}
