// Package ids encodes internal 64-bit identifiers as opaque, prefixed strings
// at API boundaries. Clients must treat the values as opaque identifiers and
// never derive authorization from them.
package ids

import (
	"strconv"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
)

// Resource prefixes used in opaque identifiers.
const (
	Tenant                   = "t_"
	User                     = "u_"
	Membership               = "mem_"
	Invitation               = "inv_"
	Role                     = "role_"
	Permission               = "perm_"
	LegalEntity              = "le_"
	Department               = "dept_"
	Position                 = "pos_"
	JobLevel                 = "jl_"
	Employee                 = "emp_"
	Employment               = "empl_"
	JobAssignment            = "ja_"
	FileObject               = "file_"
	OnboardingCase           = "ob_"
	Probation                = "pr_"
	Offboarding              = "off_"
	LeaveType                = "lt_"
	LeaveAccount             = "lacc_"
	LeaveApp                 = "la_"
	LeaveSegment             = "lseg_"
	LedgerEntry              = "led_"
	WorkflowDef              = "wfd_"
	WorkflowVer              = "wfv_"
	WorkflowInst             = "wf_"
	WorkflowTask             = "wft_"
	WorkflowAction           = "wfa_"
	KnowledgeBase            = "kb_"
	Document                 = "doc_"
	DocumentACL              = "dacl_"
	Chunk                    = "chunk_"
	Citation                 = "cit_"
	Conversation             = "conv_"
	Message                  = "msg_"
	AttendancePunch          = "pun_"
	Overtime                 = "ot_"
	BusinessTrip             = "bt_"
	Adjustment               = "adj_"
	Shift                    = "shf_"
	ShiftSchedule            = "sch_"
	AttendanceDailyResult    = "adr_"
	AttendanceMonthlySummary = "ams_"
	Agent                    = "agent_"
	AgentVersion             = "agv_"
	Tool                     = "tool_"
	Run                      = "run_"
	RunStep                  = "step_"
	RunEvent                 = "evt_"
	Approval                 = "apr_"
	ToolInvocation           = "tinv_"
	Memory                   = "memo_"
	Notification             = "ntf_"
	Requisition              = "req_"
	JobOpening               = "job_"
	Candidate                = "cand_"
	CandidateDocument        = "cdoc_"
	EmploymentDocument       = "edoc_"
	CertificateRequest       = "cert_"
	ResumeParse              = "rpr_"
	ContributionRule         = "crule_"
	StatutoryProfile         = "sprof_"
	Application              = "app_"
	Interview                = "intv_"
	Offer                    = "offer_"
	PayStructure             = "pst_"
	Compensation             = "comp_"
	PayrollPeriod            = "pp_"
	PayrollRun               = "prun_"
	Payslip                  = "slip_"
	PerfCycle                = "pcy_"
	PerfTemplate             = "ptpl_"
	PerfSection              = "psec_"
	PerfReview               = "prev_"
	PerfGoal                 = "pgoal_"
	PerfInterviewNote        = "pnote_"
	TrainingCourse           = "trn_"
	TrainingSession          = "trs_"
	Enrollment               = "tre_"
	AuditEvent               = "aud_"
	Plan                     = "plan_"
	Subscription             = "sub_"
	Invoice                  = "inv_"
	Webhook                  = "whk_"
	AnalyticsQuery           = "aq_"
	Reference                = "ref_"
)

// Encode renders an internal identifier as prefix + lower-case base36.
func Encode(prefix string, id uint64) string {
	return prefix + strconv.FormatUint(id, 36)
}

// Decode parses an opaque identifier produced by Encode.
func Decode(prefix, value string) (uint64, error) {
	if !strings.HasPrefix(value, prefix) {
		return 0, invalidID()
	}
	raw := value[len(prefix):]
	if raw == "" || raw != strings.ToLower(raw) {
		return 0, invalidID()
	}
	id, err := strconv.ParseUint(raw, 36, 64)
	if err != nil || id == 0 {
		return 0, invalidID()
	}
	return id, nil
}

func invalidID() error {
	return apperr.BadRequest.WithDetail("标识符格式不正确。")
}
