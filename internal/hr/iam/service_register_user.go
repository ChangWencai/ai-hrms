package iam

import (
	"context"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/auth"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/secrets"
	"gorm.io/gorm"
)

// RegisterUserInput is the individual account registration payload. It creates
// a global user with a verified phone credential and no tenant membership; the
// account is only usable after accepting an invitation or creating a tenant.
type RegisterUserInput struct {
	DisplayName      string
	Phone            string
	Password         string
	VerificationCode string
}

// UserRegistrationView is the safe registration response.
type UserRegistrationView struct {
	UserID      string    `json:"userId"`
	DisplayName string    `json:"displayName"`
	PhoneMasked string    `json:"phoneMasked"`
	CreatedAt   time.Time `json:"createdAt"`
}

// RegisterUser creates a personal account so an invited employee can log in,
// verify the invited email and accept the invitation.
func (s *Service) RegisterUser(ctx context.Context, input RegisterUserInput) (UserRegistrationView, error) {
	displayName := strings.TrimSpace(input.DisplayName)
	phone := secrets.NormalizePhone(input.Phone)
	if len([]rune(displayName)) < 1 || len([]rune(displayName)) > 60 {
		return UserRegistrationView{}, apperr.Validation(apperr.FieldError{Field: "displayName", Code: "LENGTH", Message: "姓名不能为空且不超过 60 个字符。"})
	}
	if !phonePattern.MatchString(phone) {
		return UserRegistrationView{}, apperr.Validation(apperr.FieldError{Field: "phone", Code: "INVALID_PHONE", Message: "请输入有效的中国大陆手机号。"})
	}
	if err := auth.ValidatePasswordPolicy(input.Password); err != nil {
		return UserRegistrationView{}, apperr.Validation(apperr.FieldError{Field: "password", Code: "WEAK_PASSWORD", Message: "密码至少 10 位，需同时包含字母和数字。"})
	}
	if err := s.verifyCode(ctx, "user_registration", []byte(phone), input.VerificationCode); err != nil {
		return UserRegistrationView{}, err
	}
	phoneHash := s.cipher.LookupHash(phone)
	if _, err := s.store.IdentityByProviderSubject(ctx, ProviderPhone, phoneHash); err == nil {
		return UserRegistrationView{}, apperr.New(409, "PHONE_ALREADY_REGISTERED", "Phone already registered", "该手机号已注册，请直接登录。")
	} else if !apperr.Is(err, "AUTHENTICATION_REQUIRED") {
		return UserRegistrationView{}, err
	}
	passwordHash, err := auth.HashPassword(input.Password)
	if err != nil {
		return UserRegistrationView{}, apperr.DependencyUnavailable
	}
	identityHint, err := s.cipher.EncryptString(phone)
	if err != nil {
		return UserRegistrationView{}, apperr.Internal
	}
	now := s.now().UTC()
	user := User{DisplayName: displayName, Status: StatusActive}
	err = s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		userID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		user.ID = userID
		if createErr := s.store.CreateUser(tx, user); createErr != nil {
			return createErr
		}
		identityID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		identity := AuthIdentity{
			ID:                    identityID,
			UserID:                userID,
			ProviderCode:          ProviderPhone,
			ProviderSubjectHash:   phoneHash,
			SubjectHintCiphertext: identityHint,
			SecretHash:            &passwordHash,
			VerifiedAt:            &now,
			Status:                StatusActive,
		}
		return s.store.CreateIdentity(tx, identity)
	})
	if err != nil {
		if appError, ok := apperr.As(err); ok {
			return UserRegistrationView{}, appError
		}
		return UserRegistrationView{}, apperr.Internal.WithDetail("账号注册失败，未创建任何数据。")
	}
	user.CreatedAt = now
	return UserRegistrationView{
		UserID:      ids.Encode(ids.User, user.ID),
		DisplayName: user.DisplayName,
		PhoneMasked: maskPhone(phone),
		CreatedAt:   now,
	}, nil
}

// maskPhone keeps the first three and last four digits.
func maskPhone(phone string) string {
	if len(phone) < 8 {
		return "***"
	}
	return phone[:3] + "****" + phone[len(phone)-4:]
}
