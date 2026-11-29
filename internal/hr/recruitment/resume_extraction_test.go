package recruitment

import (
	"testing"

	"example.com/aihr/hrms/internal/platform/documentparser"
)

func TestExtractResumeKeepsSourceEvidenceWithoutGuessing(t *testing.T) {
	fields, evidence := extractResume([]documentparser.Section{
		{Page: 1, Text: "个人简历\n姓名：张示例\n邮箱：hr-test@example.invalid\n手机：13800000000\n工作年限：5年\n性别：不应被抽取\n教育背景\n2016—2020 示例大学 计算机专业\n工作经历\n2020—2025 示例公司 后端开发"},
		{Page: 2, Text: "项目经历\n人事账本：负责对账\n专业技能：Go、MySQL、Redis\n婚姻状况：不应被抽取"},
	})
	if fields.Name != "张示例" || fields.Email != "hr-test@example.invalid" || fields.Phone != "13800000000" || fields.Years == nil || *fields.Years != 5 {
		t.Fatalf("identity/contact/years = %+v", fields)
	}
	if len(fields.Education) != 1 || len(fields.Employment) != 1 || len(fields.Projects) != 1 || len(fields.Skills) != 3 {
		t.Fatalf("sections = %+v", fields)
	}
	for _, proof := range evidence {
		if proof.Section == 2 && proof.Line == 3 && proof.Page == 2 && proof.Field == "skills" && proof.Quote == "专业技能：Go、MySQL、Redis" {
			return
		}
	}
	t.Fatalf("missing page-linked skills evidence: %+v", evidence)
}

func TestExtractResumeDoesNotInferYearsFromDates(t *testing.T) {
	fields, evidence := extractResume([]documentparser.Section{{Text: "Professional Experience\n2020--2025 Engineer\nAge: 35"}})
	if fields.Years != nil || fields.Name != "" || len(fields.Employment) != 1 || len(evidence) != 1 {
		t.Fatalf("unexpected unsupported facts = %+v, %+v", fields, evidence)
	}
}
