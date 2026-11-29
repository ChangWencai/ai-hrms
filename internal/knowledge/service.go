package knowledge

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/blob"
	"example.com/aihr/hrms/internal/platform/documentparser"
	"example.com/aihr/hrms/internal/platform/embedding"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/store"
	"example.com/aihr/hrms/internal/platform/tenant"
	"example.com/aihr/hrms/internal/platform/vectorstore"
	"gorm.io/gorm"
)

// Event types emitted by the knowledge domain.
const (
	EventDocumentIndexed = "com.aihr.knowledge.document.indexed.v1"
	EventAccessRevoked   = "com.aihr.knowledge.document.access_revoked.v1"
)

// Identity resolves the caller's ACL principals.
type Identity interface {
	AccessPrinciples(ctx context.Context) (uint64, []uint64, error)
	MembershipExists(ctx context.Context, tenantID, membershipID uint64) (bool, error)
	RoleExists(ctx context.Context, tenantID, roleID uint64) (bool, error)
}

// EmploymentDirectory resolves the caller's department for ACL evaluation.
type EmploymentDirectory interface {
	SelfDepartmentID(ctx context.Context) (uint64, bool)
}

// OrgDirectory validates department principals.
type OrgDirectory interface {
	DepartmentExists(ctx context.Context, tenantID, departmentID uint64) (bool, error)
}

// Options configures the knowledge service.
type Options struct {
	Store            *Store
	Cipher           *secrets.Cipher
	Blob             blob.Store
	Outbox           *outbox.Writer
	Audit            *audit.Store
	Identity         Identity
	Embedding        embedding.Provider
	Vectors          vectorstore.Index
	VectorCollection string
	Employment       EmploymentDirectory
	Org              OrgDirectory
	UploadTTL        time.Duration
	MaxUploadBytes   int64
	Log              *slog.Logger
}

// Service implements knowledge base, document and search use cases.
type Service struct {
	store            *Store
	cipher           *secrets.Cipher
	blob             blob.Store
	outbox           *outbox.Writer
	audit            *audit.Store
	identity         Identity
	embedding        embedding.Provider
	vectors          vectorstore.Index
	vectorCollection string
	reconcileMu      sync.Mutex
	reconcileAfter   documentCursor
	employment       EmploymentDirectory
	org              OrgDirectory
	uploadTTL        time.Duration
	maxUploadBytes   int64
	log              *slog.Logger
	now              func() time.Time
	parseBinary      func(context.Context, string, []byte) ([]documentparser.Section, error)
}

// NewService builds the knowledge service.
func NewService(options Options) (*Service, error) {
	switch {
	case options.Store == nil:
		return nil, errors.New("knowledge store is required")
	case options.Cipher == nil:
		return nil, errors.New("knowledge cipher is required")
	case options.Blob == nil:
		return nil, errors.New("knowledge service requires a blob store")
	case options.Identity == nil:
		return nil, errors.New("knowledge service requires the identity surface")
	}
	logger := options.Log
	if logger == nil {
		logger = slog.Default()
	}
	uploadTTL := options.UploadTTL
	if uploadTTL <= 0 {
		uploadTTL = 15 * time.Minute
	}
	maxBytes := options.MaxUploadBytes
	if maxBytes <= 0 {
		maxBytes = 10 << 20
	}
	return &Service{
		store:            options.Store,
		cipher:           options.Cipher,
		blob:             options.Blob,
		outbox:           options.Outbox,
		audit:            options.Audit,
		identity:         options.Identity,
		embedding:        options.Embedding,
		vectors:          options.Vectors,
		vectorCollection: options.VectorCollection,
		employment:       options.Employment,
		org:              options.Org,
		uploadTTL:        uploadTTL,
		maxUploadBytes:   maxBytes,
		log:              logger,
		now:              time.Now,
		parseBinary:      documentparser.Parse,
	}, nil
}

func (s *Service) actor(ctx context.Context) (tenant.Context, error) {
	return tenant.FromContext(ctx)
}

func (s *Service) recordAudit(ctx context.Context, tx *gorm.DB, actionCode, resourceType string, resourceID uint64) error {
	if s.audit == nil {
		return nil
	}
	return s.audit.Record(ctx, tx, audit.Event{ActionCode: actionCode, ResourceType: resourceType, ResourceID: resourceID})
}

// ---------------------------------------------------------------- bases

// BaseView is the API projection of a knowledge base.
type BaseView struct {
	KnowledgeBaseID   string    `json:"knowledgeBaseId"`
	Code              string    `json:"code"`
	Name              string    `json:"name"`
	DefaultVisibility string    `json:"defaultVisibility"`
	Status            string    `json:"status"`
	CreatedAt         time.Time `json:"createdAt"`
}

func baseView(record Base) BaseView {
	return BaseView{
		KnowledgeBaseID:   ids.Encode(ids.KnowledgeBase, record.ID),
		Code:              record.Code,
		Name:              record.Name,
		DefaultVisibility: record.DefaultVisibility,
		Status:            record.Status,
		CreatedAt:         record.CreatedAt,
	}
}

// CreateBaseInput creates a knowledge base.
type CreateBaseInput struct {
	Code              string
	Name              string
	DefaultVisibility string
}

var baseCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)

// ListBases returns the tenant knowledge bases.
func (s *Service) ListBases(ctx context.Context) ([]BaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.Bases(ctx, actor.TenantID)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]BaseView, 0, len(records))
	for _, record := range records {
		result = append(result, baseView(record))
	}
	return result, nil
}

// CreateBase creates a knowledge base.
func (s *Service) CreateBase(ctx context.Context, input CreateBaseInput) (BaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return BaseView{}, err
	}
	code := strings.TrimSpace(input.Code)
	name := strings.TrimSpace(input.Name)
	if !baseCodePattern.MatchString(code) {
		return BaseView{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "INVALID_CODE", Message: "知识库代码需为 2-32 位小写字母、数字、下划线或连字符。"})
	}
	if name == "" || len(name) > 128 {
		return BaseView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "INVALID_NAME", Message: "知识库名称不能为空且不超过 128 个字符。"})
	}
	visibility := strings.TrimSpace(input.DefaultVisibility)
	if visibility == "" {
		visibility = VisibilityTenant
	}
	if visibility != VisibilityTenant && visibility != VisibilityRestricted {
		return BaseView{}, apperr.Validation(apperr.FieldError{Field: "defaultVisibility", Code: "INVALID_VISIBILITY", Message: "默认可见范围仅支持 tenant 或 restricted。"})
	}
	if _, err := s.store.BaseByCode(ctx, actor.TenantID, code); err == nil {
		return BaseView{}, apperr.New(409, "KNOWLEDGE_BASE_CODE_EXISTS", "Knowledge base exists", "知识库代码已存在。")
	}
	id, err := s.store.NewID()
	if err != nil {
		return BaseView{}, apperr.Internal
	}
	record := Base{
		TenantID:              actor.TenantID,
		ID:                    id,
		Code:                  code,
		Name:                  name,
		DefaultVisibility:     visibility,
		Status:                "active",
		CreatedByMembershipID: actor.MembershipID,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateBase(tx, record); createErr != nil {
			if store.IsDuplicate(createErr) {
				// Concurrent creation with the same code: report the documented conflict.
				return apperr.New(409, "KNOWLEDGE_BASE_CODE_EXISTS", "Knowledge base exists", "知识库代码已存在。")
			}
			return createErr
		}
		return s.recordAudit(ctx, tx, "knowledge.base.create", "knowledge_base", id)
	})
	if err != nil {
		return BaseView{}, apperr.From(err)
	}
	created, err := s.store.BaseByID(ctx, actor.TenantID, id)
	if err != nil {
		return BaseView{}, apperr.From(err)
	}
	return baseView(created), nil
}
