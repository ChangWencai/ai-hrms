package knowledge

import (
	"context"
	"errors"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/store"
	"gorm.io/gorm"
)

// Store provides tenant-scoped knowledge persistence.
type Store struct {
	db     *gorm.DB
	nextID func() (uint64, error)
}

// NewStore builds a knowledge store.
func NewStore(db *gorm.DB, nextID func() (uint64, error)) (*Store, error) {
	if db == nil || nextID == nil {
		return nil, errors.New("knowledge store requires a database and ID generator")
	}
	return &Store{db: db, nextID: nextID}, nil
}

// NewID allocates an internal identifier.
func (s *Store) NewID() (uint64, error) { return s.nextID() }

// DB exposes the database for transaction composition inside the domain.
func (s *Store) DB() *gorm.DB { return s.db }

func (s *Store) conn(tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx
	}
	return s.db
}

// ---------------------------------------------------------------- bases

// CreateBase inserts a knowledge base.
func (s *Store) CreateBase(tx *gorm.DB, record Base) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		// Keep the duplicate identity visible: the caller maps it to a 409
		// conflict, and wrapping the error here would hide the race.
		if store.IsDuplicate(err) {
			return err
		}
		return errors.New("could not create knowledge base")
	}
	return nil
}

// BaseByID loads one knowledge base.
func (s *Store) BaseByID(ctx context.Context, tenantID, id uint64) (Base, error) {
	var record Base
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Base{}, apperr.NotFound
	}
	if err != nil {
		return Base{}, errors.New("could not read knowledge base")
	}
	return record, nil
}

// BaseByCode loads a knowledge base by tenant-unique code.
func (s *Store) BaseByCode(ctx context.Context, tenantID uint64, code string) (Base, error) {
	var record Base
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND code = ?", tenantID, code).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Base{}, apperr.NotFound
	}
	if err != nil {
		return Base{}, errors.New("could not read knowledge base")
	}
	return record, nil
}

// Bases lists the tenant knowledge bases.
func (s *Store) Bases(ctx context.Context, tenantID uint64) ([]Base, error) {
	var records []Base
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("code ASC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list knowledge bases")
	}
	return records, nil
}

// ---------------------------------------------------------------- file objects

// CreateFileObject inserts an upload record.
func (s *Store) CreateFileObject(tx *gorm.DB, record FileObject) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create file object")
	}
	return nil
}

// FileObjectByID loads one upload record.
func (s *Store) FileObjectByID(ctx context.Context, tenantID, id uint64) (FileObject, error) {
	var record FileObject
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return FileObject{}, apperr.NotFound
	}
	if err != nil {
		return FileObject{}, errors.New("could not read file object")
	}
	return record, nil
}

// UpdateFileObject applies a partial update.
func (s *Store) UpdateFileObject(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&FileObject{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update file object")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// ---------------------------------------------------------------- documents

// CreateDocument inserts a document draft.
func (s *Store) CreateDocument(tx *gorm.DB, record Document) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create knowledge document")
	}
	return nil
}

// DocumentByID loads one document.
func (s *Store) DocumentByID(ctx context.Context, tenantID, id uint64) (Document, error) {
	return s.document(s.db.WithContext(ctx), tenantID, id)
}

// DocumentByIDTx loads one document inside a transaction.
func (s *Store) DocumentByIDTx(tx *gorm.DB, tenantID, id uint64) (Document, error) {
	return s.document(tx, tenantID, id)
}

func (s *Store) document(db *gorm.DB, tenantID, id uint64) (Document, error) {
	var record Document
	err := db.Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Document{}, apperr.NotFound
	}
	if err != nil {
		return Document{}, errors.New("could not read knowledge document")
	}
	return record, nil
}

// UpdateDocument applies a partial update.
func (s *Store) UpdateDocument(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&Document{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update knowledge document")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// Documents lists the documents of the given bases ordered by creation time.
func (s *Store) Documents(ctx context.Context, tenantID uint64, baseIDs []uint64, status string, limit int) ([]Document, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if len(baseIDs) > 0 {
		query = query.Where("knowledge_base_id IN ?", baseIDs)
	}
	if status != "" {
		query = query.Where("processing_status = ?", status)
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var records []Document
	if err := query.Order("created_at DESC, id DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list knowledge documents")
	}
	return records, nil
}

func (s *Store) indexedDocuments(ctx context.Context, tenantID uint64, baseIDs, documentIDs []uint64, limit int) ([]Document, error) {
	query := s.db.WithContext(ctx).
		Where("tenant_id = ? AND processing_status = ? AND archived_at IS NULL", tenantID, DocumentIndexed)
	if len(baseIDs) > 0 {
		query = query.Where("knowledge_base_id IN ?", baseIDs)
	}
	if len(documentIDs) > 0 {
		query = query.Where("id IN ?", documentIDs)
	}
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	var records []Document
	if err := query.Order("created_at DESC, id DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list indexed documents")
	}
	return records, nil
}

func (s *Store) activeChunksByIDs(ctx context.Context, tenantID uint64, documentIDs, chunkIDs []uint64) ([]Chunk, error) {
	if len(documentIDs) == 0 || len(chunkIDs) == 0 {
		return nil, nil
	}
	var records []Chunk
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND document_id IN ? AND id IN ? AND status = ?", tenantID, documentIDs, chunkIDs, "active").
		Find(&records).Error; err != nil {
		return nil, errors.New("could not rehydrate knowledge chunks")
	}
	return records, nil
}

// ---------------------------------------------------------------- ACL

// ReplaceACL deletes and reinserts the ACL rows of one document.
func (s *Store) ReplaceACL(tx *gorm.DB, tenantID, documentID uint64, rows []DocumentACL) error {
	if err := s.conn(tx).Where("tenant_id = ? AND document_id = ?", tenantID, documentID).Delete(&DocumentACL{}).Error; err != nil {
		return errors.New("could not replace document ACL")
	}
	if len(rows) == 0 {
		return nil
	}
	if err := s.conn(tx).Create(&rows).Error; err != nil {
		return errors.New("could not insert document ACL")
	}
	return nil
}

// ACL lists the grants of one document.
func (s *Store) ACL(ctx context.Context, tenantID, documentID uint64) ([]DocumentACL, error) {
	var records []DocumentACL
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND document_id = ?", tenantID, documentID).
		Order("principal_type ASC, principal_id ASC").
		Find(&records).Error; err != nil {
		return nil, errors.New("could not read document ACL")
	}
	return records, nil
}

// ACLForDocuments loads the ACL rows of several documents.
func (s *Store) ACLForDocuments(ctx context.Context, tenantID uint64, documentIDs []uint64) (map[uint64][]DocumentACL, error) {
	result := map[uint64][]DocumentACL{}
	if len(documentIDs) == 0 {
		return result, nil
	}
	var records []DocumentACL
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND document_id IN ?", tenantID, documentIDs).
		Find(&records).Error; err != nil {
		return nil, errors.New("could not read document ACL")
	}
	for _, record := range records {
		result[record.DocumentID] = append(result[record.DocumentID], record)
	}
	return result, nil
}

// ---------------------------------------------------------------- chunks

// CreateChunks inserts the chunk rows of one document.
func (s *Store) CreateChunks(tx *gorm.DB, rows []Chunk) error {
	if len(rows) == 0 {
		return nil
	}
	if err := s.conn(tx).Create(&rows).Error; err != nil {
		return errors.New("could not create knowledge chunks")
	}
	return nil
}

// DeleteChunks removes the chunks of one document.
func (s *Store) DeleteChunks(tx *gorm.DB, tenantID, documentID uint64) error {
	if err := s.conn(tx).Where("tenant_id = ? AND document_id = ?", tenantID, documentID).Delete(&Chunk{}).Error; err != nil {
		return errors.New("could not delete knowledge chunks")
	}
	return nil
}

// ChunksByDocuments loads active chunks for a set of documents.
func (s *Store) ChunksByDocuments(ctx context.Context, tenantID uint64, documentIDs []uint64, limit int) ([]Chunk, error) {
	if len(documentIDs) == 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 4000 {
		limit = 4000
	}
	var records []Chunk
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND document_id IN ? AND status = ?", tenantID, documentIDs, "active").
		Order("document_id ASC, chunk_index ASC").
		Limit(limit).
		Find(&records).Error; err != nil {
		return nil, errors.New("could not read knowledge chunks")
	}
	return records, nil
}

// ChunkByID loads one chunk.
func (s *Store) ChunkByID(ctx context.Context, tenantID, id uint64) (Chunk, error) {
	var record Chunk
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Chunk{}, apperr.NotFound
	}
	if err != nil {
		return Chunk{}, errors.New("could not read knowledge chunk")
	}
	return record, nil
}

// ChunksByDocument lists the chunks of one document in order.
func (s *Store) ChunksByDocument(ctx context.Context, tenantID, documentID uint64) ([]Chunk, error) {
	var records []Chunk
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND document_id = ? AND status = ?", tenantID, documentID, "active").
		Order("chunk_index ASC").
		Find(&records).Error; err != nil {
		return nil, errors.New("could not read knowledge chunks")
	}
	return records, nil
}

var _ = time.Now

type documentCursor struct{ tenantID, documentID uint64 }

// finalizedDocuments lists finalized documents for index reconciliation. The
// background job runs without a tenant scope, so callers must iterate rows and
// pass each row's tenant to scoped operations.
func (s *Store) finalizedDocuments(ctx context.Context, after documentCursor, limit int) ([]Document, error) {
	query := s.db.WithContext(ctx).Where("processing_status = ? AND archived_at IS NULL", DocumentIndexed)
	if after.tenantID != 0 {
		query = query.Where("(tenant_id > ? OR (tenant_id = ? AND id > ?))", after.tenantID, after.tenantID, after.documentID)
	}
	var records []Document
	if err := query.Order("tenant_id ASC, id ASC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list finalized documents")
	}
	return records, nil
}
