package model

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"math/big"
	"os"
	"strings"
	"unicode"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AgentError is a safe business validation message, never a database error.
type AgentError string

func (e AgentError) Error() string { return string(e) }

const MaxAgentCents int64 = 9000000000000000

// Agent grades describe commercial terms, never invitation depth.
type AgentLevel struct {
	ID      int    `json:"id"`
	Name    string `json:"name" gorm:"type:varchar(80);uniqueIndex"`
	RateBPS int    `json:"rate_bps"`
	Enabled bool   `json:"enabled"`
}
type AgentMember struct {
	UserID          int   `json:"user_id" gorm:"primaryKey;autoIncrement:false"`
	LevelID         int   `json:"level_id" gorm:"index"`
	Enabled         bool  `json:"enabled"`
	OverrideRateBPS *int  `json:"override_rate_bps"`
	UpdatedAt       int64 `json:"updated_at"`
}
type AgentAccount struct {
	UserID         int   `json:"user_id" gorm:"primaryKey;autoIncrement:false"`
	AvailableCents int64 `json:"available_cents"`
	FrozenCents    int64 `json:"frozen_cents"`
	DebtCents      int64 `json:"debt_cents"`
	WithdrawnCents int64 `json:"withdrawn_cents"`
}

// AgentLedger is append-only. Balances and deltas permit reconciliation without
// exposing encrypted bank details or mixing cash with gateway quota.
type AgentLedger struct {
	ID             int    `json:"id"`
	UserID         int    `json:"user_id" gorm:"index"`
	EventKey       string `json:"event_key" gorm:"type:varchar(120);uniqueIndex"`
	Kind           string `json:"kind" gorm:"type:varchar(40)"`
	ReferenceID    int    `json:"reference_id"`
	ActorID        int    `json:"actor_id"`
	AvailableDelta int64  `json:"available_delta"`
	FrozenDelta    int64  `json:"frozen_delta"`
	DebtDelta      int64  `json:"debt_delta"`
	AvailableCents int64  `json:"available_cents"`
	FrozenCents    int64  `json:"frozen_cents"`
	DebtCents      int64  `json:"debt_cents"`
	CreatedAt      int64  `json:"created_at"`
}
type AgentCommission struct {
	ID                     int    `json:"id"`
	TopUpID                int    `json:"top_up_id" gorm:"uniqueIndex:idx_agent_order_user"`
	TradeNo                string `json:"trade_no" gorm:"type:varchar(255);index"`
	UserID                 int    `json:"user_id" gorm:"uniqueIndex:idx_agent_order_user;index"`
	AgentName              string `json:"agent_name,omitempty" gorm:"-"`
	InviteeID              int    `json:"invitee_id"`
	InviteeName            string `json:"invitee_name,omitempty" gorm:"-"`
	PaidCents              int64  `json:"paid_cents"`
	RateBPS                int    `json:"rate_bps"`
	CoveredRateBPS         int    `json:"covered_rate_bps"`
	ReferralDeductionCents int64  `json:"referral_deduction_cents"`
	AmountCents            int64  `json:"amount_cents"`
	PathSnapshot           string `json:"path_snapshot" gorm:"type:text"`
	Status                 string `json:"status" gorm:"type:varchar(16);index:idx_agent_due"`
	CreatedAt              int64  `json:"created_at"`
	AvailableAt            int64  `json:"available_at" gorm:"index:idx_agent_due"`
	SettledAt              int64  `json:"settled_at"`
}

// A row for every new completed top-up, including exclusions, prevents backfill.
type AgentOrderSnapshot struct {
	TopUpID      int    `json:"top_up_id" gorm:"primaryKey;autoIncrement:false"`
	Eligible     bool   `json:"eligible"`
	Reason       string `json:"reason" gorm:"type:varchar(80)"`
	Currency     string `json:"currency" gorm:"type:varchar(12)"`
	PaidCents    int64  `json:"paid_cents"`
	PathSnapshot string `json:"path_snapshot" gorm:"type:text"`
	CreatedAt    int64  `json:"created_at"`
}
type AgentBankCard struct {
	UserID           int    `json:"user_id" gorm:"primaryKey;autoIncrement:false"`
	EncryptedDetails string `json:"-" gorm:"type:text"`
	UpdatedAt        int64  `json:"updated_at"`
}
type AgentBankDetails struct {
	AccountName string `json:"account_name"`
	BankName    string `json:"bank_name"`
	Branch      string `json:"branch"`
	CardNumber  string `json:"card_number"`
}
type AgentWithdrawal struct {
	RequestKey    string `json:"-" gorm:"type:varchar(80);uniqueIndex:idx_agent_withdrawal_request"`
	ID            int    `json:"id"`
	UserID        int    `json:"user_id" gorm:"index;uniqueIndex:idx_agent_withdrawal_request"`
	AmountCents   int64  `json:"amount_cents"`
	FeeBPS        int    `json:"fee_bps"`
	FeeCents      int64  `json:"fee_cents"`
	NetCents      int64  `json:"net_cents"`
	Status        string `json:"status" gorm:"type:varchar(24);index"`
	EncryptedBank string `json:"-" gorm:"type:text"`
	CreatedAt     int64  `json:"created_at"`
	ReviewedAt    int64  `json:"reviewed_at"`
	ReviewerID    int    `json:"reviewer_id"`
	PaidAt        int64  `json:"paid_at"`
	PayerID       int    `json:"payer_id"`
	BankReference string `json:"bank_reference" gorm:"type:varchar(120)"`
	Reason        string `json:"reason" gorm:"type:varchar(500)"`
}
type AgentCommissionReversal struct {
	ID                int    `json:"id"`
	TopUpID           int    `json:"top_up_id" gorm:"uniqueIndex"`
	Reason            string `json:"reason" gorm:"type:varchar(500)"`
	ExternalReference string `json:"external_reference" gorm:"type:varchar(255)"`
	ActorID           int    `json:"actor_id"`
	CreatedAt         int64  `json:"created_at"`
}

// AgentCommissionBackfill freezes an explicit, once-per-order reward backfill.
type AgentCommissionBackfill struct {
	ID            int      `json:"id"`
	TopUpID       int      `json:"top_up_id" gorm:"uniqueIndex"`
	TradeNo       string   `json:"trade_no" gorm:"type:varchar(255)"`
	ActorID       int      `json:"actor_id"`
	ActorUsername string   `json:"actor_username" gorm:"-"`
	Reason        string   `json:"reason" gorm:"type:varchar(500)"`
	PreviewHash   string   `json:"-" gorm:"type:varchar(64)"`
	Snapshot      LongText `json:"-"`
	CreatedAt     int64    `json:"created_at"`
}

// In-transaction business trail is retained even when the separate audit DB is
// unavailable. No raw bank data is ever written here.
type AgentOperation struct {
	ID          int    `json:"id"`
	Kind        string `json:"kind" gorm:"type:varchar(40);index"`
	ReferenceID int    `json:"reference_id" gorm:"index"`
	ActorID     int    `json:"actor_id"`
	Detail      string `json:"detail" gorm:"type:text"`
	CreatedAt   int64  `json:"created_at"`
}

// Lock order: top-up (when present), shared finance/relationship guard, then
// account/commission/withdrawal rows. SQLite acquires a write lock with UPDATE;
// MySQL/PostgreSQL use the same durable row lock across application nodes.
func lockAgentFinance(tx *gorm.DB) error {
	guard := Option{Key: "referral_relationship_lock", Value: "1"}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&guard).Error; err != nil {
		return err
	}
	if err := tx.Model(&Option{}).Where(&Option{Key: guard.Key}).Update("value", gorm.Expr("value")).Error; err != nil {
		return err
	}
	return lockForUpdate(tx).Where(&Option{Key: guard.Key}).First(&guard).Error
}

// Integer multiply/divide, with optional half-up rounding, cannot overflow on
// intermediate products even for the maximum safe JSON cash amount.
func agentRatio(amount, numerator, denominator int64, round bool) int64 {
	if amount <= 0 || numerator <= 0 || denominator <= 0 {
		return 0
	}
	product := new(big.Int).Mul(big.NewInt(amount), big.NewInt(numerator))
	if round {
		product.Add(product, big.NewInt(denominator/2))
	}
	product.Div(product, big.NewInt(denominator))
	if !product.IsInt64() {
		return MaxAgentCents + 1
	}
	return product.Int64()
}
func agentCommissionCents(paid int64, rate, covered int) int64 {
	return agentRatio(paid, int64(max(0, rate-covered)), 10000, false)
}
func agentAccount(tx *gorm.DB, userID int) (*AgentAccount, error) {
	account := AgentAccount{UserID: userID}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&account).Error; err != nil {
		return nil, err
	}
	if err := lockForUpdate(tx).First(&account, userID).Error; err != nil {
		return nil, err
	}
	return &account, nil
}
func appendAgentLedger(tx *gorm.DB, a *AgentAccount, kind string, ref, actor int, available, frozen, debt int64) error {
	if a.AvailableCents+available < 0 || a.FrozenCents+frozen < 0 || a.DebtCents+debt < 0 || a.AvailableCents+available > MaxAgentCents || a.FrozenCents+frozen > MaxAgentCents || a.DebtCents+debt > MaxAgentCents || a.WithdrawnCents > MaxAgentCents {
		return AgentError("代理资金余额超出范围")
	}
	a.AvailableCents += available
	a.FrozenCents += frozen
	a.DebtCents += debt
	entry := AgentLedger{UserID: a.UserID, EventKey: fmt.Sprintf("%s:%d:%d", kind, ref, a.UserID), Kind: kind, ReferenceID: ref, ActorID: actor, AvailableDelta: available, FrozenDelta: frozen, DebtDelta: debt, AvailableCents: a.AvailableCents, FrozenCents: a.FrozenCents, DebtCents: a.DebtCents, CreatedAt: common.GetTimestamp()}
	if err := tx.Create(&entry).Error; err != nil {
		return err
	}
	return tx.Save(a).Error
}
func agentOperation(tx *gorm.DB, kind string, ref, actor int, detail string) error {
	return tx.Create(&AgentOperation{Kind: kind, ReferenceID: ref, ActorID: actor, Detail: detail, CreatedAt: common.GetTimestamp()}).Error
}

func agentBankCipher() (cipher.AEAD, error) {
	// Refuse ephemeral startup secrets: otherwise a restart could lose bank data.
	if os.Getenv("CRYPTO_SECRET") == "" && os.Getenv("SESSION_SECRET") == "" {
		return nil, AgentError("银行卡加密需要配置持久化 CRYPTO_SECRET 或 SESSION_SECRET")
	}
	key := sha256.Sum256([]byte("agent-bank-v1:" + common.CryptoSecret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
func encryptAgentBank(userID int, b AgentBankDetails) (string, error) {
	aead, err := agentBankCipher()
	if err != nil {
		return "", err
	}
	payload, err := common.Marshal(b)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	encrypted := aead.Seal(nonce, nonce, payload, []byte(fmt.Sprintf("agent-bank:%d", userID)))
	return base64.StdEncoding.EncodeToString(encrypted), nil
}
func DecryptAgentBank(userID int, encrypted string) (AgentBankDetails, error) {
	var details AgentBankDetails
	aead, err := agentBankCipher()
	if err != nil {
		return details, err
	}
	raw, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil || len(raw) < aead.NonceSize() {
		return details, AgentError("银行卡资料无法解密")
	}
	payload, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], []byte(fmt.Sprintf("agent-bank:%d", userID)))
	if err != nil {
		return details, AgentError("银行卡资料无法解密")
	}
	err = common.Unmarshal(payload, &details)
	return details, err
}
func MaskAgentBank(b AgentBankDetails) AgentBankDetails {
	if len(b.CardNumber) > 4 {
		b.CardNumber = strings.Repeat("*", len(b.CardNumber)-4) + b.CardNumber[len(b.CardNumber)-4:]
	}
	name := []rune(b.AccountName)
	if len(name) > 1 {
		b.AccountName = string(name[:1]) + strings.Repeat("*", len(name)-1)
	}
	return b
}
func SaveAgentBank(userID int, b AgentBankDetails) error {
	b.AccountName = strings.TrimSpace(b.AccountName)
	b.BankName = strings.TrimSpace(b.BankName)
	b.Branch = strings.TrimSpace(b.Branch)
	b.CardNumber = strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(b.CardNumber), " ", ""), "-", "")
	if b.AccountName == "" || b.BankName == "" || len(b.AccountName) > 200 || len(b.BankName) > 200 || len(b.Branch) > 200 || len(b.CardNumber) < 12 || len(b.CardNumber) > 32 || strings.IndexFunc(b.CardNumber, func(r rune) bool { return !unicode.IsDigit(r) || r > '9' }) >= 0 {
		return AgentError("请填写有效的收款人、银行名称和银行卡号")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := lockAgentFinance(tx); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&AgentMember{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return AgentError("尚未开通代理账户")
		}
		encrypted, err := encryptAgentBank(userID, b)
		if err != nil {
			return err
		}
		card := AgentBankCard{UserID: userID, EncryptedDetails: encrypted, UpdatedAt: common.GetTimestamp()}
		if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&card).Error; err != nil {
			return err
		}
		return agentOperation(tx, "bank_updated", userID, userID, "收款银行卡已更新")
	})
}
