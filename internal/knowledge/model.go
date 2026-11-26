// Package knowledge owns enterprise knowledge bases, uploaded documents,
// document ACLs and encrypted chunks. Search enforces tenant, status, effective
// period and document ACL filtering before any content is returned.
package knowledge

import (
	"time"

	"example.com/aihr/hrms/internal/platform/types"
)

// Document processing states.
const (
	DocumentDraft   = "draft"
	DocumentQueued  = "queued"
	DocumentIndexed = "indexed"
	DocumentFailed  = "failed"
)

// ACL principal types.
const (
	PrincipalMembership = "membership"
	PrincipalRole       = "role"
	PrincipalDepartment = "department"
)

// ACL permissions.
const (
	PermissionRead = "read"
)

// Visibility values.
const (
	VisibilityTenant     = "tenant"
	VisibilityRestricted = "restricted"
)

// FileObject is one stored upload.
type FileObject struct {
	TenantID               uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_file_objects_storage_key,priority:1"`
	ID                     uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	StorageProvider        string    `gorm:"column:storage_provider;size:32;not null;uniqueIndex:uq_file_objects_storage_key,priority:2"`
	ObjectKey              string    `gorm:"column:object_key;size:512;not null;uniqueIndex:uq_file_objects_storage_key,priority:3"`
	OriginalNameCiphertext []byte    `gorm:"column:original_name_ciphertext;type:varbinary(1024)"`
	MimeType               string    `gorm:"column:mime_type;size:128;not null"`
	ByteSize               int64     `gorm:"column:byte_size;not null;default:0"`
	ContentSHA256          []byte    `gorm:"column:content_sha256;type:binary(32)"`
	EncryptionKeyVersion   *string   `gorm:"column:encryption_key_version;size:64"`
	Classification         string    `gorm:"column:classification;size:32;not null;default:internal"`
	CreatedByMembershipID  *uint64   `gorm:"column:created_by_membership_id"`
	CreatedAt              time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (FileObject) TableName() string { return "file_objects" }

// Base is one knowledge base.
type Base struct {
	TenantID              uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_knowledge_bases_code,priority:1"`
	ID                    uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code                  string    `gorm:"column:code;size:64;not null;uniqueIndex:uq_knowledge_bases_code,priority:2"`
	Name                  string    `gorm:"column:name;size:128;not null"`
	DefaultVisibility     string    `gorm:"column:default_visibility;size:32;not null;default:tenant"`
	Status                string    `gorm:"column:status;size:24;not null;default:active"`
	CreatedByMembershipID uint64    `gorm:"column:created_by_membership_id;not null"`
	CreatedAt             time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Base) TableName() string { return "knowledge_bases" }

// Document is one uploaded, versioned knowledge document.
type Document struct {
	TenantID              uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_knowledge_document_version,priority:1"`
	ID                    uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	KnowledgeBaseID       uint64     `gorm:"column:knowledge_base_id;not null;uniqueIndex:uq_knowledge_document_version,priority:2"`
	FileObjectID          uint64     `gorm:"column:file_object_id;not null"`
	DocumentTitle         string     `gorm:"column:document_title;size:255;not null"`
	VersionNo             uint32     `gorm:"column:version_no;not null;default:1;uniqueIndex:uq_knowledge_document_version,priority:4"`
	Visibility            string     `gorm:"column:visibility;size:32;not null"`
	Classification        string     `gorm:"column:classification;size:32;not null;default:internal"`
	SourceURICiphertext   []byte     `gorm:"column:source_uri_ciphertext;type:varbinary(1024)"`
	ContentSHA256         []byte     `gorm:"column:content_sha256;type:binary(32);not null;uniqueIndex:uq_knowledge_document_version,priority:3"`
	ProcessingStatus      string     `gorm:"column:processing_status;size:24;not null;default:draft"`
	EffectiveFrom         *time.Time `gorm:"column:effective_from;type:date"`
	EffectiveTo           *time.Time `gorm:"column:effective_to;type:date"`
	ArchivedAt            *time.Time `gorm:"column:archived_at"`
	ACLVersion            uint64     `gorm:"column:acl_version;not null;default:1"`
	CreatedByMembershipID uint64     `gorm:"column:created_by_membership_id;not null"`
	CreatedAt             time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Document) TableName() string { return "knowledge_documents" }

// DocumentACL grants read access to one principal.
type DocumentACL struct {
	TenantID       uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_knowledge_document_principal,priority:1"`
	ID             uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	DocumentID     uint64    `gorm:"column:document_id;not null;uniqueIndex:uq_knowledge_document_principal,priority:2"`
	PrincipalType  string    `gorm:"column:principal_type;size:24;not null;uniqueIndex:uq_knowledge_document_principal,priority:3"`
	PrincipalID    uint64    `gorm:"column:principal_id;not null;uniqueIndex:uq_knowledge_document_principal,priority:4"`
	PermissionCode string    `gorm:"column:permission_code;size:24;not null;default:read;uniqueIndex:uq_knowledge_document_principal,priority:5"`
	CreatedAt      time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (DocumentACL) TableName() string { return "knowledge_document_acl" }

// Chunk is one encrypted text slice of a document.
type Chunk struct {
	TenantID            uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_knowledge_chunk_index,priority:1"`
	ID                  uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	DocumentID          uint64     `gorm:"column:document_id;not null;uniqueIndex:uq_knowledge_chunk_index,priority:2"`
	ChunkIndex          uint32     `gorm:"column:chunk_index;not null;uniqueIndex:uq_knowledge_chunk_index,priority:3"`
	ChunkTextCiphertext []byte     `gorm:"column:chunk_text_ciphertext;type:mediumblob;not null"`
	SourcePage          *uint16    `gorm:"column:source_page"`
	SourceOffsetStart   *uint32    `gorm:"column:source_offset_start"`
	SourceOffsetEnd     *uint32    `gorm:"column:source_offset_end"`
	VectorStoreCode     string     `gorm:"column:vector_store_code;size:32;not null;default:mysql"`
	VectorRef           string     `gorm:"column:vector_ref;size:191;not null"`
	EmbeddingModelCode  string     `gorm:"column:embedding_model_code;size:96;not null;default:pending"`
	MetadataJSON        types.JSON `gorm:"column:metadata_json;type:text"`
	Status              string     `gorm:"column:status;size:24;not null;default:active"`
	CreatedAt           time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (Chunk) TableName() string { return "knowledge_chunks" }

// Models returns the knowledge models for the embedded development schema.
func Models() []any {
	return []any{&FileObject{}, &Base{}, &Document{}, &DocumentACL{}, &Chunk{}}
}
