package gzdb

import (
	"fmt"
	"time"

	"github.com/samouraiworld/zenao/backend/zeni"
	"gorm.io/gorm"
)

type PaymentAccount struct {
	gorm.Model
	CommunityID            uint      `gorm:"not null;index:idx_payment_accounts_community_platform,unique;index:idx_payment_accounts_community_id"`
	Community              Community `gorm:"foreignKey:CommunityID"`
	PlatformType           string    `gorm:"not null;index:idx_payment_accounts_community_platform,unique;index:idx_payment_accounts_platform_account"`
	PlatformAccountID      string    `gorm:"not null;index:idx_payment_accounts_platform_account"`
	OnboardingState        string    `gorm:"not null"`
	StartedAt              time.Time `gorm:"not null"`
	VerificationState      string    `gorm:"not null;default:pending"`
	LastVerifiedAt         *time.Time
	VerificationGeneration uint64 `gorm:"not null;default:0"`
	VerificationLeaseUntil *time.Time
	BusinessName           string `gorm:"not null;default:''"`
	LegalName              string `gorm:"not null;default:''"`
	SupportEmail           string `gorm:"not null;default:''"`
	SupportPhone           string `gorm:"not null;default:''"`
	SupportURL             string `gorm:"not null;default:''"`
	BusinessAddress        string `gorm:"not null;default:''"`
	Country                string `gorm:"not null;default:''"`
}

func dbPaymentAccountToZeniPaymentAccount(dbAccount *PaymentAccount) *zeni.PaymentAccount {
	if dbAccount == nil {
		return nil
	}
	return &zeni.PaymentAccount{
		CreatedAt:         dbAccount.CreatedAt,
		UpdatedAt:         dbAccount.UpdatedAt,
		ID:                fmt.Sprintf("%d", dbAccount.ID),
		CommunityID:       fmt.Sprintf("%d", dbAccount.CommunityID),
		PlatformType:      dbAccount.PlatformType,
		PlatformAccountID: dbAccount.PlatformAccountID,
		OnboardingState:   dbAccount.OnboardingState,
		StartedAt:         dbAccount.StartedAt,
		VerificationState: dbAccount.VerificationState,
		LastVerifiedAt:    dbAccount.LastVerifiedAt,
		BusinessName:      dbAccount.BusinessName,
		LegalName:         dbAccount.LegalName,
		SupportEmail:      dbAccount.SupportEmail,
		SupportPhone:      dbAccount.SupportPhone,
		SupportURL:        dbAccount.SupportURL,
		BusinessAddress:   dbAccount.BusinessAddress,
		Country:           dbAccount.Country,
	}
}
