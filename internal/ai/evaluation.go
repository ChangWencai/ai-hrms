package ai

import (
	"context"
	"encoding/json"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/types"
	"gorm.io/gorm"
)

// EvaluationRun is one evaluation pass over a suite.
type EvaluationRun struct {
	TenantID             uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                   uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	SuiteCode            string     `gorm:"column:suite_code;size:64;not null"`
	DatasetVersion       string     `gorm:"column:dataset_version;size:64;not null"`
	AgentVersionID       uint64     `gorm:"column:agent_version_id;not null"`
	ModelCode            string     `gorm:"column:model_code;size:96;not null"`
	Status               string     `gorm:"column:status;size:24;not null;default:queued"`
	AggregateMetricsJSON types.JSON `gorm:"column:aggregate_metrics_json;type:text"`
	StartedAt            *time.Time `gorm:"column:started_at"`
	CompletedAt          *time.Time `gorm:"column:completed_at"`
	CreatedAt            time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (EvaluationRun) TableName() string { return "ai_evaluation_runs" }

// EvaluationCase is one scored case within a run.
type EvaluationCase struct {
	TenantID               uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                     uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	EvaluationRunID        uint64     `gorm:"column:evaluation_run_id;not null"`
	CaseRef                string     `gorm:"column:case_ref;size:128;not null"`
	ActualOutputCiphertext []byte     `gorm:"column:actual_output_ciphertext;type:mediumblob"`
	ScoreJSON              types.JSON `gorm:"column:score_json;type:text"`
	Status                 string     `gorm:"column:status;size:24;not null"`
	ErrorCode              *string    `gorm:"column:error_code;size:64"`
	CreatedAt              time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (EvaluationCase) TableName() string { return "ai_evaluation_cases" }

// EvaluationCaseScore is the per-case metric payload.
type EvaluationCaseScore struct {
	Matched  bool     `json:"matched"`
	Score    float64  `json:"score"`
	Expected []string `json:"expected,omitempty"`
	Actual   []string `json:"actual,omitempty"`
}

// EvaluationRunView is the API projection of an evaluation run.
type EvaluationRunView struct {
	RunID          string         `json:"runId"`
	SuiteCode      string         `json:"suiteCode"`
	DatasetVersion string         `json:"datasetVersion"`
	ModelCode      string         `json:"modelCode"`
	Status         string         `json:"status"`
	Metrics        map[string]any `json:"metrics,omitempty"`
	CreatedAt      time.Time      `json:"createdAt"`
}

// RecordEvaluation stores one evaluation run and its scored cases.
func (s *Service) RecordEvaluation(ctx context.Context, suiteCode, datasetVersion, modelCode string, cases map[string]EvaluationCaseScore) (EvaluationRunView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return EvaluationRunView{}, err
	}
	if len(cases) == 0 {
		return EvaluationRunView{}, apperr.Validation(apperr.FieldError{Field: "cases", Code: "REQUIRED", Message: "评测用例不能为空。"})
	}
	runID, err := s.store.NewID()
	if err != nil {
		return EvaluationRunView{}, apperr.Internal
	}
	now := s.now().UTC()
	matched := 0
	totalScore := 0.0
	for _, score := range cases {
		if score.Matched {
			matched++
		}
		totalScore += score.Score
	}
	passRate := float64(matched) / float64(len(cases))
	averageScore := totalScore / float64(len(cases))
	metrics := map[string]any{"caseCount": len(cases), "passRate": passRate, "averageScore": averageScore}
	encodedMetrics, _ := json.Marshal(metrics)
	run := EvaluationRun{
		TenantID: actor.TenantID, ID: runID, SuiteCode: suiteCode, DatasetVersion: datasetVersion,
		ModelCode: modelCode, Status: "completed", AggregateMetricsJSON: types.JSON(encodedMetrics),
		StartedAt: &now, CompletedAt: &now,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := tx.Create(&run).Error; createErr != nil {
			return apperr.Internal
		}
		for caseRef, score := range cases {
			caseID, idErr := s.store.NewID()
			if idErr != nil {
				return apperr.Internal
			}
			encodedScore, _ := json.Marshal(score)
			status := "failed"
			if score.Matched {
				status = "passed"
			}
			record := EvaluationCase{
				TenantID: actor.TenantID, ID: caseID, EvaluationRunID: runID, CaseRef: caseRef,
				ScoreJSON: types.JSON(encodedScore), Status: status,
			}
			if createErr := tx.Create(&record).Error; createErr != nil {
				return apperr.Internal
			}
		}
		return nil
	})
	if err != nil {
		return EvaluationRunView{}, apperr.From(err)
	}
	return EvaluationRunView{
		RunID: ids.Encode(ids.Run, runID), SuiteCode: suiteCode, DatasetVersion: datasetVersion,
		ModelCode: modelCode, Status: "completed", Metrics: metrics, CreatedAt: run.CreatedAt,
	}, nil
}

// EvaluationCaseSpec is one case fed to the planner.
type EvaluationCaseSpec struct {
	Query         string
	ExpectedTools []string
}

// EvaluateSuite plans each case with the configured gateway and scores tool
// selection against the expectation. It performs no writes; callers persist the
// result through RecordEvaluation.
func (s *Service) EvaluateSuite(ctx context.Context, cases map[string]EvaluationCaseSpec) (map[string]EvaluationCaseScore, error) {
	if len(cases) == 0 {
		return nil, apperr.Validation(apperr.FieldError{Field: "cases", Code: "REQUIRED", Message: "评测用例不能为空。"})
	}
	if s.gateway == nil {
		return nil, apperr.DependencyUnavailable.WithDetail("未配置模型网关。")
	}
	tools := builtinTools()
	results := make(map[string]EvaluationCaseScore, len(cases))
	for caseRef, spec := range cases {
		plan, err := s.gateway.Plan(ctx, PlanRequest{Query: spec.Query, Tools: tools})
		if err != nil {
			results[caseRef] = EvaluationCaseScore{Matched: false, Score: 0, Expected: spec.ExpectedTools}
			continue
		}
		actual := make([]string, 0, len(plan.ToolCalls))
		seen := map[string]struct{}{}
		for _, call := range plan.ToolCalls {
			actual = append(actual, call.Code)
			seen[call.Code] = struct{}{}
		}
		matched := len(spec.ExpectedTools) == 0
		if len(spec.ExpectedTools) > 0 {
			matched = true
			for _, expected := range spec.ExpectedTools {
				if _, ok := seen[expected]; !ok {
					matched = false
					break
				}
			}
		}
		score := 0.0
		if matched {
			score = 1
		}
		results[caseRef] = EvaluationCaseScore{Matched: matched, Score: score, Expected: spec.ExpectedTools, Actual: actual}
	}
	return results, nil
}

// ListEvaluations returns recent evaluation runs for the tenant.
func (s *Service) ListEvaluations(ctx context.Context, limit int) ([]EvaluationRunView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var records []EvaluationRun
	if err := s.store.DB().WithContext(ctx).Where("tenant_id = ?", actor.TenantID).
		Order("created_at DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, apperr.Internal
	}
	views := make([]EvaluationRunView, 0, len(records))
	for _, record := range records {
		view := EvaluationRunView{
			RunID: ids.Encode(ids.Run, record.ID), SuiteCode: record.SuiteCode,
			DatasetVersion: record.DatasetVersion, ModelCode: record.ModelCode,
			Status: record.Status, CreatedAt: record.CreatedAt,
		}
		if len(record.AggregateMetricsJSON) > 0 {
			metrics := map[string]any{}
			if decodeErr := json.Unmarshal(record.AggregateMetricsJSON, &metrics); decodeErr == nil {
				view.Metrics = metrics
			}
		}
		views = append(views, view)
	}
	return views, nil
}
