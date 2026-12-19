// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"encoding/hex"
	"errors"
	"fmt"
	"slices"

	"github.com/alchemillahq/sylve/internal/db/models"
	"github.com/alchemillahq/sylve/pkg/totp"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	mfaProtocol      = 3
	MaxRecoveryCodes = 10
)

var (
	ErrRecoveryCodeNotFound = errors.New("recovery_code_not_found")
	errInvalidSylveUserMFA  = errors.New("invalid_sylve_user_mfa")
)

type SylveUserMFA struct {
	SylveUserID   uint              `gorm:"primaryKey;autoIncrement:false" json:"sylveUserId"`
	TOTPSecret    string            `gorm:"column:totp_secret;not null" json:"totpSecret"`
	RecoveryCodes models.StringList `gorm:"column:recovery_codes;type:text;not null;default:'[]'" json:"recoveryCodes"`
}

func (SylveUserMFA) TableName() string { return "sylve_user_mfa" }

type SylveUserMFASet struct {
	Username      string            `json:"username"`
	TOTPSecret    string            `json:"totpSecret"`
	RecoveryCodes models.StringList `json:"recoveryCodes"`
	KeepTokenHash string            `json:"keepTokenHash"`
}

type SylveUserMFAClear struct {
	Username      string `json:"username"`
	KeepTokenHash string `json:"keepTokenHash"`
}

type SylveUserRecoveryCodeUse struct {
	Username string `json:"username"`
	CodeHash string `json:"codeHash"`
}

type SylveUserCreateWithMFA struct {
	User SylveUser       `json:"user"`
	MFA  SylveUserMFASet `json:"mfa"`
}

func ValidRecoveryCodeHash(hash string) bool {
	decoded, err := hex.DecodeString(hash)
	return err == nil && len(decoded) == 32 && hex.EncodeToString(decoded) == hash
}

func validMFAState(secret string, codes models.StringList) error {
	if !totp.ValidSecret(secret) || len(codes) > MaxRecoveryCodes {
		return errInvalidSylveUserMFA
	}
	for _, code := range codes {
		if !ValidRecoveryCodeHash(code) {
			return errInvalidSylveUserMFA
		}
	}
	return nil
}

func sharedUserNamed(db *gorm.DB, username string) (SylveUser, error) {
	var user SylveUser
	if err := db.Where("username = ?", username).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return user, fmt.Errorf("sylve_user_not_found: %w", err)
		}
		return user, err
	}
	return user, nil
}

func upsertSylveUserMFA(db *gorm.DB, userID uint, secret string, codes models.StringList) error {
	if codes == nil {
		codes = models.StringList{}
	}
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "sylve_user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"totp_secret", "recovery_codes"}),
	}).Create(&SylveUserMFA{SylveUserID: userID, TOTPSecret: secret, RecoveryCodes: codes}).Error
}

func RegisterSylveUserMFAHandlers(f *FSMDispatcher) {
	OnSince(f, mfaProtocol, "sylve_user_mfa", "set", func(db *gorm.DB, set *SylveUserMFASet) error {
		if err := validMFAState(set.TOTPSecret, set.RecoveryCodes); err != nil {
			return err
		}
		user, err := sharedUserNamed(db, set.Username)
		if err != nil {
			return err
		}
		if err := upsertSylveUserMFA(db, user.ID, set.TOTPSecret, set.RecoveryCodes); err != nil {
			return err
		}
		return mirrorSylveUserKeeping(db, user.Username, set.KeepTokenHash)
	})
	OnSince(f, mfaProtocol, "sylve_user_mfa", "clear", func(db *gorm.DB, clear *SylveUserMFAClear) error {
		user, err := sharedUserNamed(db, clear.Username)
		if err != nil {
			return err
		}
		if err := db.Where("sylve_user_id = ?", user.ID).Delete(&SylveUserMFA{}).Error; err != nil {
			return err
		}
		return mirrorSylveUserKeeping(db, user.Username, clear.KeepTokenHash)
	})
	OnSince(f, mfaProtocol, "sylve_user_mfa", "use_recovery_code", func(db *gorm.DB, use *SylveUserRecoveryCodeUse) error {
		user, err := sharedUserNamed(db, use.Username)
		if err != nil {
			return err
		}
		var mfa SylveUserMFA
		if err := db.Where("sylve_user_id = ?", user.ID).Limit(1).Find(&mfa).Error; err != nil {
			return err
		}
		index := slices.Index(mfa.RecoveryCodes, use.CodeHash)
		if mfa.SylveUserID == 0 || index < 0 {
			return ErrRecoveryCodeNotFound
		}
		remaining := slices.Delete(slices.Clone(mfa.RecoveryCodes), index, index+1)
		if err := db.Model(&SylveUserMFA{}).Where("sylve_user_id = ?", user.ID).
			Update("recovery_codes", models.StringList(remaining)).Error; err != nil {
			return err
		}
		return mirrorSylveUser(db, user.Username)
	})
	OnSince(f, mfaProtocol, "sylve_user", "create_with_mfa", func(db *gorm.DB, create *SylveUserCreateWithMFA) error {
		user := create.User
		if user.Username == "" || user.Password == "" || create.MFA.Username != user.Username {
			return fmt.Errorf("invalid_sylve_user")
		}
		if err := validMFAState(create.MFA.TOTPSecret, create.MFA.RecoveryCodes); err != nil {
			return err
		}
		user.ID = 0
		result := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&user)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 1 {
			if err := upsertSylveUserMFA(db, user.ID, create.MFA.TOTPSecret, create.MFA.RecoveryCodes); err != nil {
				return err
			}
		}
		return mirrorSylveUser(db, user.Username)
	})
}

func RevokeUserTokensExceptTx(db *gorm.DB, userID uint, keepTokenHash string) error {
	if keepTokenHash == "" {
		return db.Where("user_id = ?", userID).Delete(&models.Token{}).Error
	}
	var tokens []models.Token
	if err := db.Select("id", "token").Where("user_id = ?", userID).Find(&tokens).Error; err != nil {
		return err
	}
	ids := make([]uint, 0, len(tokens))
	for _, token := range tokens {
		if models.TokenHash(token.Token) != keepTokenHash {
			ids = append(ids, token.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return db.Where("id IN ?", ids).Delete(&models.Token{}).Error
}
