package authz

const (
	ActionExport   = "export"
	ActionDelete   = "delete"
	ActionReview   = "review"
	ActionGrant    = "grant"
	ActionReset    = "reset"
	ActionRevoke   = "revoke"
	ActionGenerate = "generate"
	ActionStatus   = "status"
	ActionEmail    = "email"
	ActionQuota    = "quota"
	ActionSecurity = "security"
	ActionComplete = "complete"
	ActionPay      = "pay"
)

var (
	AgentRead               = Permission{"agent", ActionRead}
	AgentWrite              = Permission{"agent", ActionWrite}
	WithdrawalRead          = Permission{"withdrawal", ActionRead}
	WithdrawalReview        = Permission{"withdrawal", ActionReview}
	WithdrawalPay           = Permission{"withdrawal", ActionPay}
	AgentReversalWrite      = Permission{"agent_reversal", ActionWrite}
	CommissionBackfillWrite = Permission{"commission_backfill", ActionWrite}
	UserRead                = Permission{"user", ActionRead}
	UserWrite               = Permission{"user", ActionWrite}
	UserDelete              = Permission{"user", ActionDelete}
	UserStatus              = Permission{"user", ActionStatus}
	UserEmail               = Permission{"user", ActionEmail}
	UserQuota               = Permission{"user", ActionQuota}
	UserSecurity            = Permission{"user", ActionSecurity}
	OrderRead               = Permission{"order", ActionRead}
	OrderExport             = Permission{"order", ActionExport}
	OrderComplete           = Permission{"order", ActionComplete}
	InvoiceRead             = Permission{"invoice", ActionRead}
	InvoiceReview           = Permission{"invoice", ActionReview}
	InvoiceExport           = Permission{"invoice", ActionExport}
	BusinessReportRead      = Permission{"business_report", ActionRead}
	BusinessReportExport    = Permission{"business_report", ActionExport}
	StatisticsRead          = Permission{"statistics", ActionRead}
	SubscriptionRead        = Permission{"subscription", ActionRead}
	SubscriptionWrite       = Permission{"subscription", ActionWrite}
	SubscriptionGrant       = Permission{"subscription", ActionGrant}
	SubscriptionReset       = Permission{"subscription", ActionReset}
	SubscriptionRevoke      = Permission{"subscription", ActionRevoke}
	RedemptionRead          = Permission{"redemption", ActionRead}
	RedemptionWrite         = Permission{"redemption", ActionWrite}
	RedemptionDelete        = Permission{"redemption", ActionDelete}
	RedemptionGenerate      = Permission{"redemption", ActionGenerate}
	QualityRead             = Permission{"quality_test", ActionRead}
	QualityWrite            = Permission{"quality_test", ActionWrite}
	QualityOperate          = Permission{"quality_test", ActionOperate}
	QualityReview           = Permission{"quality_test", ActionReview}
	LogRead                 = Permission{"log", ActionRead}
	TaskRead                = Permission{"task", ActionRead}
	VendorRead              = Permission{"vendor", ActionRead}
	VendorWrite             = Permission{"vendor", ActionWrite}
	VendorDelete            = Permission{"vendor", ActionDelete}
	ModelRead               = Permission{"model", ActionRead}
	ModelWrite              = Permission{"model", ActionWrite}
	ModelDelete             = Permission{"model", ActionDelete}
	DeploymentRead          = Permission{"deployment", ActionRead}
	DeploymentWrite         = Permission{"deployment", ActionWrite}
	DeploymentDelete        = Permission{"deployment", ActionDelete}
	DeploymentOperate       = Permission{"deployment", ActionOperate}
	GroupRead               = Permission{"group", ActionRead}
	GroupWrite              = Permission{"group", ActionWrite}
	GroupDelete             = Permission{"group", ActionDelete}
)

func init() {
	resources := []struct {
		key, label string
		actions    []string
	}{
		{"agent", "Agent Management", []string{ActionRead, ActionWrite}},
		{"withdrawal", "Withdrawal Finance", []string{ActionRead, ActionReview, ActionPay}},
		{"agent_reversal", "Commission Reversals", []string{ActionWrite}},
		{"commission_backfill", "Commission backfills", []string{ActionWrite}},
		{"user", "User Management", []string{ActionRead, ActionWrite, ActionDelete, ActionStatus, ActionEmail, ActionQuota, ActionSecurity}},
		{"order", "Order Details", []string{ActionRead, ActionExport, ActionComplete}},
		{"invoice", "Invoice Review", []string{ActionRead, ActionReview, ActionExport}},
		{"business_report", "Business Report", []string{ActionRead, ActionExport}},
		{"statistics", "Operations Statistics", []string{ActionRead}},
		{"subscription", "Subscription Management", []string{ActionRead, ActionWrite, ActionGrant, ActionReset, ActionRevoke}},
		{"redemption", "Redemption Codes", []string{ActionRead, ActionWrite, ActionDelete, ActionGenerate}},
		{"quality_test", "Quality Tests", []string{ActionRead, ActionWrite, ActionOperate, ActionReview}},
		{"log", "Usage Logs", []string{ActionRead}},
		{"task", "Task Logs", []string{ActionRead}},
		{"vendor", "Vendors", []string{ActionRead, ActionWrite, ActionDelete}},
		{"model", "Models", []string{ActionRead, ActionWrite, ActionDelete}},
		{"deployment", "Model Deployments", []string{ActionRead, ActionWrite, ActionDelete, ActionOperate}},
		{"group", "User Groups", []string{ActionRead, ActionWrite, ActionDelete}},
	}
	labels := map[string]string{
		ActionRead: "View", ActionWrite: "Create and edit", ActionDelete: "Delete",
		ActionExport: "Export", ActionReview: "Review", ActionOperate: "Run operations",
		ActionGrant: "Grant subscriptions", ActionReset: "Reset subscriptions", ActionRevoke: "Revoke subscriptions",
		ActionGenerate: "Generate redemption codes", ActionStatus: "Enable or disable users",
		ActionEmail: "Send user emails", ActionQuota: "Adjust user balance", ActionSecurity: "Reset account security",
		ActionComplete: "Complete unpaid orders", ActionPay: "Register bank payment",
	}
	for _, resource := range resources {
		definition := ResourceDefinition{Resource: resource.key, LabelKey: resource.label}
		for _, action := range resource.actions {
			entry := ActionDefinition{Action: action, LabelKey: labels[action], DefaultRoles: []string{BuiltInRoleAdmin}}
			if (resource.key == "withdrawal" && action != ActionRead) || action == ActionExport || (resource.key == "invoice" && action == ActionReview) {
				entry.Requires = []Permission{{resource.key, ActionRead}}
			}
			definition.Actions = append(definition.Actions, entry)
		}
		RegisterResource(definition)
	}
}
