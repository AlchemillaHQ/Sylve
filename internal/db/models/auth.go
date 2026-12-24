// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package models

import (
	"crypto/sha256"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

type StringList []string

func (l StringList) Value() (driver.Value, error) {
	if l == nil {
		return "[]", nil
	}
	data, err := json.Marshal([]string(l))
	if err != nil {
		return nil, err
	}
	return string(data), nil
}

func (l *StringList) Scan(value any) error {
	var data []byte
	switch v := value.(type) {
	case nil:
		*l = StringList{}
		return nil
	case string:
		data = []byte(v)
	case []byte:
		data = v
	default:
		return fmt.Errorf("string_list_unsupported_type: %T", value)
	}
	if len(data) == 0 {
		*l = StringList{}
		return nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err != nil {
		return err
	}
	if list == nil {
		list = []string{}
	}
	*l = list
	return nil
}

func TokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

type User struct {
	ID                  uint       `gorm:"primarykey" json:"id"`
	Username            string     `gorm:"unique" json:"username"`
	FullName            string     `json:"fullName"`
	Email               string     `json:"email"`
	Password            string     `json:"-"`
	Notes               string     `json:"notes"`
	TOTP                string     `gorm:"column:totp" json:"-"`
	TOTPLastStep        int64      `gorm:"column:totp_last_step;not null;default:0" json:"-"`
	RecoveryCodes       StringList `gorm:"column:recovery_codes;type:text;not null;default:'[]'" json:"-"`
	Admin               bool       `json:"admin"`
	ConfirmGuestActions bool       `json:"confirmGuestActions" gorm:"not null;default:false"`
	UID                 int        `json:"uid"`
	Shell               string     `json:"shell" gorm:"default:'/usr/sbin/nologin'"`
	HomeDirectory       string     `json:"homeDirectory" gorm:"default:'/nonexistent'"`
	HomeDirPerms        uint       `json:"homeDirPerms" gorm:"default:493"`
	SSHPublicKey        string     `json:"sshPublicKey"`
	DisablePassword     bool       `json:"disablePassword"`
	Locked              bool       `json:"locked"`
	DoasEnabled         bool       `json:"doasEnabled"`
	PrimaryGroupID      *uint      `json:"primaryGroupId" gorm:"index"`
	Source              string     `json:"source" gorm:"default:'local';index"`
	ExternallyManaged   bool       `json:"externallyManaged" gorm:"not null;default:false"`
	Shared              bool       `json:"shared" gorm:"not null;default:false"`
	SharedClusterID     string     `json:"-" gorm:"not null;default:''"`
	SharedUserID        uint       `json:"-" gorm:"not null;default:0"`
	CreatedAt           time.Time  `gorm:"autoCreateTime" json:"createdAt"`
	UpdatedAt           time.Time  `gorm:"autoUpdateTime" json:"updatedAt"`
	LastLoginTime       time.Time  `json:"lastLoginTime"`

	Tokens []Token `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE" json:"tokens,omitempty"`
	Groups []Group `gorm:"many2many:user_groups;constraint:OnDelete:CASCADE" json:"groups,omitempty"`
}

type Group struct {
	ID                uint      `gorm:"primarykey" json:"id"`
	Name              string    `gorm:"unique" json:"name"`
	Notes             string    `json:"notes"`
	ExternallyManaged bool      `json:"externallyManaged" gorm:"not null;default:false"`
	CreatedAt         time.Time `gorm:"autoCreateTime" json:"createdAt"`
	UpdatedAt         time.Time `gorm:"autoUpdateTime" json:"updatedAt"`
	Users             []User    `gorm:"many2many:user_groups;constraint:OnDelete:CASCADE" json:"users,omitempty"`
}

type PAMIdentity struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	Username  string    `gorm:"uniqueIndex;not null" json:"username"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"createdAt"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updatedAt"`
}

type Token struct {
	ID        uint      `gorm:"primarykey" json:"id,omitempty"`
	UserID    uint      `json:"userId,omitempty"`
	Token     string    `gorm:"index:,unique" json:"token,omitempty"`
	AuthType  string    `json:"authType,omitempty"`
	Expiry    time.Time `json:"expiry,omitempty"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"createdAt,omitempty"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updatedAt,omitempty"`

	User *User `gorm:"constraint:OnUpdate:CASCADE,OnDelete:SET NULL" json:"user,omitempty"`
}

type WebAuthnCredential struct {
	ID           uint      `gorm:"primarykey" json:"id"`
	UserID       uint      `gorm:"index;not null" json:"userId"`
	CredentialID string    `gorm:"uniqueIndex;not null" json:"credentialId"`
	Label        string    `gorm:"default:''" json:"label"`
	Data         []byte    `gorm:"type:blob;not null" json:"-"`
	CreatedAt    time.Time `gorm:"autoCreateTime" json:"createdAt"`
	UpdatedAt    time.Time `gorm:"autoUpdateTime" json:"updatedAt"`

	User *User `gorm:"constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"user,omitempty"`
}

type WebAuthnChallenge struct {
	ID          uint      `gorm:"primarykey" json:"id"`
	RequestID   string    `gorm:"uniqueIndex;not null" json:"requestId"`
	UserID      *uint     `gorm:"index" json:"userId,omitempty"`
	Type        string    `gorm:"index;not null" json:"type"`
	SessionData []byte    `gorm:"type:blob;not null" json:"-"`
	Used        bool      `gorm:"index;default:false" json:"used"`
	Attempts    int       `gorm:"not null;default:0" json:"-"`
	ExpiresAt   time.Time `gorm:"index;not null" json:"expiresAt"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"createdAt"`
	UpdatedAt   time.Time `gorm:"autoUpdateTime" json:"updatedAt"`
}

type SystemSecrets struct {
	ID        uint   `gorm:"primarykey"`
	Name      string `gorm:"primarykey,unique"`
	Data      string
	CreatedAt time.Time `gorm:"autoCreateTime" json:"createdAt,omitempty"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updatedAt,omitempty"`
}
