package ai

import (
	"context"
	"errors"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store provides tenant-scoped AI persistence.
type Store struct {
	db     *gorm.DB
	nextID func() (uint64, error)
}

// NewStore builds an AI store.
func NewStore(db *gorm.DB, nextID func() (uint64, error)) (*Store, error) {
	if db == nil || nextID == nil {
		return nil, errors.New("ai store requires a database and ID generator")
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

// ---------------------------------------------------------------- agent + tools

// CreateAgent inserts the built-in agent definition.
func (s *Store) CreateAgent(tx *gorm.DB, record Agent) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create ai agent")
	}
	return nil
}

// CreateAgentVersion inserts a published agent version.
func (s *Store) CreateAgentVersion(tx *gorm.DB, record AgentVersion) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create ai agent version")
	}
	return nil
}

// ActiveAgentVersion loads the published version of the tenant default agent.
func (s *Store) ActiveAgentVersion(ctx context.Context, tenantID uint64) (AgentVersion, error) {
	var record AgentVersion
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND status = ?", tenantID, "published").
		Order("version_no DESC").
		First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AgentVersion{}, apperr.NotFound
	}
	if err != nil {
		return AgentVersion{}, errors.New("could not read ai agent version")
	}
	return record, nil
}

// AgentVersionByID loads one agent version.
func (s *Store) AgentVersionByID(ctx context.Context, tenantID, id uint64) (AgentVersion, error) {
	var record AgentVersion
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AgentVersion{}, apperr.NotFound
	}
	if err != nil {
		return AgentVersion{}, errors.New("could not read ai agent version")
	}
	return record, nil
}

// CreateTool inserts a tool directory row.
func (s *Store) CreateTool(tx *gorm.DB, record Tool) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create ai tool")
	}
	return nil
}

// CreateAgentTool binds a tool to an agent version.
func (s *Store) CreateAgentTool(tx *gorm.DB, record AgentTool) error {
	return s.conn(tx).Create(&record).Error
}

// ToolsByCodesTx is the transaction-scoped variant of ToolsByCodes.
func (s *Store) ToolsByCodesTx(tx *gorm.DB, tenantID uint64, codes []string) (map[string]Tool, error) {
	result := map[string]Tool{}
	if len(codes) == 0 {
		return result, nil
	}
	var rows []Tool
	if err := tx.Where("tenant_id = ? AND tool_code IN ?", tenantID, codes).Find(&rows).Error; err != nil {
		return nil, errors.New("could not read tools")
	}
	for _, row := range rows {
		result[row.ToolCode] = row
	}
	return result, nil
}

// AgentVersionIDsTx is the transaction-scoped variant of AgentVersionIDs.
func (s *Store) AgentVersionIDsTx(tx *gorm.DB, tenantID uint64, limit int) ([]uint64, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var ids []uint64
	if err := tx.Model(&AgentVersion{}).
		Where("tenant_id = ?", tenantID).Order("version_no DESC").Limit(limit).
		Pluck("id", &ids).Error; err != nil {
		return nil, errors.New("could not list agent versions")
	}
	return ids, nil
}

// BoundToolIDsByVersionTx is the transaction-scoped variant of BoundToolIDsByVersion.
func (s *Store) BoundToolIDsByVersionTx(tx *gorm.DB, tenantID, agentVersionID uint64) (map[uint64]struct{}, error) {
	var ids []uint64
	if err := tx.Model(&AgentTool{}).
		Where("tenant_id = ? AND agent_version_id = ?", tenantID, agentVersionID).
		Pluck("tool_id", &ids).Error; err != nil {
		return nil, errors.New("could not read agent tool bindings")
	}
	result := make(map[uint64]struct{}, len(ids))
	for _, id := range ids {
		result[id] = struct{}{}
	}
	return result, nil
}

// AgentToolBindings reads enabled and disabled bindings together so an
// intentionally disabled version is distinguishable from a legacy one.
func (s *Store) AgentToolBindings(ctx context.Context, tenantID, agentVersionID uint64) ([]AgentTool, error) {
	var bindings []AgentTool
	if err := s.db.WithContext(ctx).Select("tool_id", "enabled").
		Where("tenant_id = ? AND agent_version_id = ?", tenantID, agentVersionID).Find(&bindings).Error; err != nil {
		return nil, errors.New("could not read agent tool bindings")
	}
	return bindings, nil
}

// AgentToolIDs lists the enabled tool ids bound to an agent version.
func (s *Store) AgentToolIDs(ctx context.Context, tenantID, agentVersionID uint64) ([]uint64, error) {
	var ids []uint64
	if err := s.db.WithContext(ctx).Model(&AgentTool{}).
		Where("tenant_id = ? AND agent_version_id = ? AND enabled = ?", tenantID, agentVersionID, true).
		Pluck("tool_id", &ids).Error; err != nil {
		return nil, errors.New("could not read agent tool bindings")
	}
	return ids, nil
}

// BoundToolIDsByVersion lists the tool ids already bound to an agent version.
func (s *Store) BoundToolIDsByVersion(ctx context.Context, tenantID, agentVersionID uint64) (map[uint64]struct{}, error) {
	ids, err := s.AgentToolIDs(ctx, tenantID, agentVersionID)
	if err != nil {
		return nil, err
	}
	result := make(map[uint64]struct{}, len(ids))
	for _, id := range ids {
		result[id] = struct{}{}
	}
	return result, nil
}

// AgentVersionIDs lists the agent versions of a tenant, newest first.
func (s *Store) AgentVersionIDs(ctx context.Context, tenantID uint64, limit int) ([]uint64, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var ids []uint64
	if err := s.db.WithContext(ctx).Model(&AgentVersion{}).
		Where("tenant_id = ?", tenantID).Order("version_no DESC").Limit(limit).
		Pluck("id", &ids).Error; err != nil {
		return nil, errors.New("could not list agent versions")
	}
	return ids, nil
}

// ToolCodesForTenant returns the tool codes a tenant already has.
func (s *Store) ToolCodesForTenant(ctx context.Context, tenantID uint64, codes []string) (map[string]struct{}, error) {
	return s.toolCodes(ctx, s.db.WithContext(ctx), tenantID, codes)
}

// ToolCodesForTenantTx is the transaction-scoped variant used during provisioning.
func (s *Store) ToolCodesForTenantTx(tx *gorm.DB, tenantID uint64, codes []string) (map[string]struct{}, error) {
	return s.toolCodes(context.Background(), tx, tenantID, codes)
}

func (s *Store) toolCodes(ctx context.Context, db *gorm.DB, tenantID uint64, codes []string) (map[string]struct{}, error) {
	result := map[string]struct{}{}
	if len(codes) == 0 {
		return result, nil
	}
	var rows []struct {
		ToolCode string `gorm:"column:tool_code"`
	}
	if err := db.WithContext(ctx).Model(&Tool{}).
		Where("tenant_id = ? AND tool_code IN ?", tenantID, codes).
		Select("tool_code").Scan(&rows).Error; err != nil {
		return nil, errors.New("could not read tool catalogue")
	}
	for _, row := range rows {
		result[row.ToolCode] = struct{}{}
	}
	return result, nil
}

// ToolsByCodes loads active tools by code.
func (s *Store) ToolsByCodes(ctx context.Context, tenantID uint64, codes []string) (map[string]Tool, error) {
	result := map[string]Tool{}
	if len(codes) == 0 {
		return result, nil
	}
	var records []Tool
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND status = ? AND tool_code IN ?", tenantID, "active", codes).
		Find(&records).Error; err != nil {
		return nil, errors.New("could not read ai tools")
	}
	for _, record := range records {
		result[record.ToolCode] = record
	}
	return result, nil
}

// ToolByID resolves the exact tool record captured by an invocation.
func (s *Store) ToolByID(ctx context.Context, tenantID, id uint64) (Tool, error) {
	var record Tool
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Tool{}, apperr.NotFound
	}
	if err != nil {
		return Tool{}, errors.New("could not read ai tool")
	}
	return record, nil
}

// ---------------------------------------------------------------- conversations

// CreateConversation inserts a conversation.
func (s *Store) CreateConversation(tx *gorm.DB, record Conversation) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create ai conversation")
	}
	return nil
}

// ConversationByID loads one conversation.
func (s *Store) ConversationByID(ctx context.Context, tenantID, id uint64) (Conversation, error) {
	var record Conversation
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Conversation{}, apperr.NotFound
	}
	if err != nil {
		return Conversation{}, errors.New("could not read ai conversation")
	}
	return record, nil
}

// Conversations lists the conversations of one owner.
func (s *Store) Conversations(ctx context.Context, tenantID, ownerMembershipID uint64, limit int) ([]Conversation, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var records []Conversation
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_membership_id = ?", tenantID, ownerMembershipID).
		Order("updated_at DESC").
		Limit(limit).
		Find(&records).Error; err != nil {
		return nil, errors.New("could not list ai conversations")
	}
	return records, nil
}

// UpdateConversation applies a partial update.
func (s *Store) UpdateConversation(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&Conversation{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update ai conversation")
	}
	return nil
}

// NextMessageSequence returns the next message sequence number.
func (s *Store) NextMessageSequence(ctx context.Context, tx *gorm.DB, tenantID, conversationID uint64) (uint64, error) {
	// Two runs of the same conversation can finish concurrently; without a lock
	// both compute the same next number and the unique index rejects the loser,
	// failing an otherwise successful run. Locking the conversation row
	// serialises the allocation.
	if lockErr := s.conn(tx).WithContext(ctx).Clauses(lockForUpdate(s.conn(tx))).
		Where("tenant_id = ? AND id = ?", tenantID, conversationID).
		First(&Conversation{}).Error; lockErr != nil {
		return 0, errors.New("could not lock the conversation")
	}
	var latest uint64
	err := s.conn(tx).WithContext(ctx).Model(&Message{}).
		Where("tenant_id = ? AND conversation_id = ?", tenantID, conversationID).
		Select("COALESCE(MAX(sequence_no), 0)").
		Scan(&latest).Error
	if err != nil {
		return 0, errors.New("could not read the message sequence")
	}
	return latest + 1, nil
}

// CreateMessage inserts one message.
func (s *Store) CreateMessage(tx *gorm.DB, record Message) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create ai message")
	}
	return nil
}

// Messages lists the messages of a conversation in sequence order.
func (s *Store) Messages(ctx context.Context, tenantID, conversationID uint64, limit int) ([]Message, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var records []Message
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND conversation_id = ?", tenantID, conversationID).
		Order("sequence_no ASC").
		Limit(limit).
		Find(&records).Error; err != nil {
		return nil, errors.New("could not list ai messages")
	}
	return records, nil
}

// RecentMessages returns the last messages of a conversation.
func (s *Store) RecentMessages(ctx context.Context, tenantID, conversationID uint64, limit int) ([]Message, error) {
	var records []Message
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND conversation_id = ?", tenantID, conversationID).
		Order("sequence_no DESC").
		Limit(limit).
		Find(&records).Error; err != nil {
		return nil, errors.New("could not list ai messages")
	}
	for left, right := 0, len(records)-1; left < right; left, right = left+1, right-1 {
		records[left], records[right] = records[right], records[left]
	}
	return records, nil
}

// ---------------------------------------------------------------- runs

// CreateRun inserts a queued run.
func (s *Store) CreateRun(tx *gorm.DB, record Run) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create ai run")
	}
	return nil
}

// RunByID loads one run.
func (s *Store) RunByID(ctx context.Context, tenantID, id uint64) (Run, error) {
	var record Run
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Run{}, apperr.NotFound
	}
	if err != nil {
		return Run{}, errors.New("could not read ai run")
	}
	return record, nil
}

// RunByIdempotencyKey loads a run by its idempotency key.
func (s *Store) RunByIdempotencyKey(ctx context.Context, tenantID uint64, key string) (Run, bool, error) {
	var record Run
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND idempotency_key = ?", tenantID, key).First(&record).Error
	switch {
	case err == nil:
		return record, true, nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return Run{}, false, nil
	default:
		return Run{}, false, errors.New("could not read ai run")
	}
}

// UpdateRun applies a partial update.
func (s *Store) UpdateRun(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&Run{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update ai run")
	}
	return nil
}

// ClaimRun atomically moves a run into the running state. It returns false when
// another process already claimed it, which is what keeps the API and the worker
// from executing the same run twice (double model calls and double billing).
// A running row may be re-claimed only when it is stale, so a crashed process does
// not strand its work.
func (s *Store) ClaimRun(tx *gorm.DB, tenantID, id uint64, now time.Time, staleBefore time.Time) (bool, error) {
	result := s.conn(tx).Model(&Run{}).
		Where("tenant_id = ? AND id = ? AND (status = ? OR (status = ? AND (started_at IS NULL OR started_at < ?)))",
			tenantID, id, RunQueued, RunRunning, staleBefore).
		Updates(map[string]any{"status": RunRunning, "started_at": now})
	if result.Error != nil {
		return false, errors.New("could not claim ai run")
	}
	return result.RowsAffected == 1, nil
}

// QueuedRuns lists runs awaiting execution across all tenants.
func (s *Store) QueuedRuns(ctx context.Context, limit int) ([]Run, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	var records []Run
	if err := s.db.WithContext(ctx).
		Where("status IN ?", []string{RunQueued, RunRunning}).
		Order("created_at ASC").
		Limit(limit).
		Find(&records).Error; err != nil {
		return nil, errors.New("could not list queued ai runs")
	}
	return records, nil
}

// Runs lists recent runs visible to one member.
func (s *Store) Runs(ctx context.Context, tenantID, membershipID uint64, status string, limit int) ([]Run, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	query := s.db.WithContext(ctx).Where("tenant_id = ? AND initiating_membership_id = ?", tenantID, membershipID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var records []Run
	if err := query.Order("created_at DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list ai runs")
	}
	return records, nil
}

// ---------------------------------------------------------------- steps + events

// CreateRunStep inserts one execution step.
func (s *Store) CreateRunStep(tx *gorm.DB, record RunStep) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create ai run step")
	}
	return nil
}

// UpdateRunStep applies a partial update.
func (s *Store) UpdateRunStep(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&RunStep{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update ai run step")
	}
	return nil
}

// NextEventSequence returns the next run event sequence. Callers inside a
// transaction must pass it so the read shares the transaction connection.
func (s *Store) NextEventSequence(ctx context.Context, tx *gorm.DB, tenantID, runID uint64) (uint64, error) {
	var latest uint64
	err := s.conn(tx).WithContext(ctx).Model(&RunEvent{}).
		Where("tenant_id = ? AND agent_run_id = ?", tenantID, runID).
		Select("COALESCE(MAX(sequence_no), 0)").
		Scan(&latest).Error
	if err != nil {
		return 0, errors.New("could not read the run event sequence")
	}
	return latest + 1, nil
}

// CreateRunEvents appends run events.
func (s *Store) CreateRunEvents(tx *gorm.DB, records []RunEvent) error {
	if len(records) == 0 {
		return nil
	}
	if err := s.conn(tx).Create(&records).Error; err != nil {
		return errors.New("could not append ai run events")
	}
	return nil
}

// RunEvents lists events after a sequence number.
func (s *Store) RunEvents(ctx context.Context, tenantID, runID, after uint64, limit int) ([]RunEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	var records []RunEvent
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND agent_run_id = ? AND sequence_no > ?", tenantID, runID, after).
		Order("sequence_no ASC").
		Limit(limit).
		Find(&records).Error; err != nil {
		return nil, errors.New("could not list ai run events")
	}
	return records, nil
}

// ---------------------------------------------------------------- tools + approvals

// CreateToolInvocation inserts a tool invocation.
func (s *Store) CreateToolInvocation(tx *gorm.DB, record ToolInvocation) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create ai tool invocation")
	}
	return nil
}

// UpdateToolInvocation applies a partial update.
func (s *Store) UpdateToolInvocation(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&ToolInvocation{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update ai tool invocation")
	}
	return nil
}

// ToolInvocationForRun loads an invocation through its tenant-scoped run step.
func (s *Store) ToolInvocationForRun(ctx context.Context, tenantID, runID, id uint64) (ToolInvocation, error) {
	var record ToolInvocation
	steps := s.db.WithContext(ctx).Model(&RunStep{}).Select("id").Where("tenant_id = ? AND agent_run_id = ?", tenantID, runID)
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ? AND agent_run_step_id IN (?)", tenantID, id, steps).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ToolInvocation{}, apperr.NotFound
	}
	if err != nil {
		return ToolInvocation{}, errors.New("could not read ai tool invocation")
	}
	return record, nil
}

// PendingApprovalByRun loads the pending confirmation of a run.
func (s *Store) PendingApprovalByRun(ctx context.Context, tenantID, runID uint64) (ApprovalRequest, ToolInvocation, bool, error) {
	var invocation ToolInvocation
	err := s.db.WithContext(ctx).
		Joins("JOIN ai_approval_requests AS ar ON ar.tenant_id = ai_tool_invocations.tenant_id AND ar.tool_invocation_id = ai_tool_invocations.id").
		Where("ai_tool_invocations.tenant_id = ? AND ai_tool_invocations.agent_run_step_id IN (SELECT id FROM ai_agent_run_steps WHERE tenant_id = ? AND agent_run_id = ?) AND ar.status = ?",
			tenantID, tenantID, runID, ConfirmationPending).
		Order("ar.created_at DESC").
		First(&invocation).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ApprovalRequest{}, ToolInvocation{}, false, nil
	}
	if err != nil {
		return ApprovalRequest{}, ToolInvocation{}, false, errors.New("could not read the pending confirmation")
	}
	var approval ApprovalRequest
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND tool_invocation_id = ? AND status = ?", tenantID, invocation.ID, ConfirmationPending).
		Order("created_at DESC").
		First(&approval).Error; err != nil {
		return ApprovalRequest{}, ToolInvocation{}, false, errors.New("could not read the confirmation request")
	}
	return approval, invocation, true, nil
}

// CreateApprovalRequest inserts a confirmation request.
func (s *Store) CreateApprovalRequest(tx *gorm.DB, record ApprovalRequest) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create ai approval request")
	}
	return nil
}

// ApprovalRequestByID loads one confirmation request.
func (s *Store) ApprovalRequestByID(ctx context.Context, tenantID, id uint64) (ApprovalRequest, error) {
	var record ApprovalRequest
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ApprovalRequest{}, apperr.NotFound
	}
	if err != nil {
		return ApprovalRequest{}, errors.New("could not read ai approval request")
	}
	return record, nil
}

// ClaimConfirmation consumes a pending user decision once, before any domain write.
func (s *Store) ClaimConfirmation(tx *gorm.DB, tenantID, runID, requestID, membershipID uint64, decision string, now time.Time) error {
	var run Run
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND id = ?", tenantID, runID).Take(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && run.Status != RunAwaitingConfirmation) {
		return apperr.InvalidState.WithDetail("该运行已不在等待确认状态。")
	}
	if err != nil {
		return errors.New("could not lock ai run for confirmation")
	}
	result := tx.Model(&ApprovalRequest{}).
		Where("tenant_id = ? AND id = ? AND requested_by_membership_id = ? AND decision_type = ? AND status = ? AND expires_at > ?",
			tenantID, requestID, membershipID, "user_confirmation", ConfirmationPending, now).
		Updates(map[string]any{"status": decision, "decided_at": now, "approved_by_membership_id": membershipID})
	if result.Error != nil {
		return errors.New("could not claim ai approval request")
	}
	if result.RowsAffected != 1 {
		return apperr.InvalidState.WithDetail("该确认请求已处理或已过期。")
	}
	return nil
}

// ---------------------------------------------------------------- memory

// CreateMemory inserts a memory item.
func (s *Store) CreateMemory(tx *gorm.DB, record MemoryItem) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create ai memory")
	}
	return nil
}

// Memories lists the memory items of one member.
func (s *Store) Memories(ctx context.Context, tenantID, membershipID uint64) ([]MemoryItem, error) {
	var records []MemoryItem
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND subject_membership_id = ? AND status = ?", tenantID, membershipID, "active").
		Order("created_at DESC").
		Find(&records).Error; err != nil {
		return nil, errors.New("could not list ai memories")
	}
	return records, nil
}

// MemoryByID loads one memory item.
func (s *Store) MemoryByID(ctx context.Context, tenantID, id uint64) (MemoryItem, error) {
	var record MemoryItem
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return MemoryItem{}, apperr.NotFound
	}
	if err != nil {
		return MemoryItem{}, errors.New("could not read ai memory")
	}
	return record, nil
}

// UpdateMemory applies a partial update.
func (s *Store) UpdateMemory(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&MemoryItem{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update ai memory")
	}
	return nil
}

var _ = time.Now

// lockForUpdate returns a row lock clause on dialects that support it. The
// embedded SQLite dev store serialises writers already, so no clause is added.
func lockForUpdate(db *gorm.DB) clause.Locking {
	if db != nil && db.Name() == "sqlite" {
		return clause.Locking{}
	}
	return clause.Locking{Strength: "UPDATE"}
}

// ToolInvocations lists recent tool invocations for governance review.
func (s *Store) ToolInvocations(ctx context.Context, tenantID uint64, status string, limit int) ([]ToolInvocation, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var records []ToolInvocation
	if err := query.Order("created_at DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list ai tool invocations")
	}
	return records, nil
}

// CountRunsSince counts the tenant's runs created at or after the given time.
// It backs the monthly AI run quota check.
func (s *Store) CountRunsSince(ctx context.Context, tenantID uint64, since time.Time) (uint64, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&Run{}).
		Where("tenant_id = ? AND created_at >= ?", tenantID, since).
		Count(&count).Error; err != nil {
		return 0, apperr.Internal
	}
	return uint64(count), nil
}
