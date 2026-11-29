package recruitment

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"example.com/aihr/hrms/internal/platform/documentparser"
)

const resumeExtractorVersion = "local-resume-v1"

// ResumeFields contains only facts explicitly present in the source. Missing
// fields are omitted, not inferred from personal details or date ranges.
type ResumeFields struct {
	Name       string   `json:"name,omitempty"`
	Email      string   `json:"email,omitempty"`
	Phone      string   `json:"phone,omitempty"`
	Years      *float64 `json:"yearsOfExperience,omitempty"`
	Education  []string `json:"education,omitempty"`
	Employment []string `json:"workExperience,omitempty"`
	Projects   []string `json:"projects,omitempty"`
	Skills     []string `json:"skills,omitempty"`
}

type resumeEvidence struct {
	Field   string `json:"field"`
	Section int    `json:"section"`
	Line    int    `json:"line"`
	Page    uint16 `json:"page,omitempty"`
	Quote   string `json:"quote"`
}

var (
	resumeEmail = regexp.MustCompile(`(?i)[a-z0-9.!#$%&'*+/=?^_\x60{|}~-]+@[a-z0-9-]+(?:\.[a-z0-9-]+)+`)
	resumePhone = regexp.MustCompile(`^\+?[\d() -]{7,25}$`)
	resumeYears = regexp.MustCompile(`(?i)^([0-9]{1,2}(?:\.[0-9]{1,2})?)\s*(?:年|years?|yrs?)?$`)
)

var resumeLabels = map[string]string{
	"姓名": "name", "名字": "name", "name": "name", "full name": "name",
	"邮箱": "email", "电子邮件": "email", "e-mail": "email", "email": "email",
	"电话": "phone", "手机号": "phone", "手机": "phone", "联系电话": "phone", "phone": "phone", "mobile": "phone", "tel": "phone",
	"工作年限": "yearsOfExperience", "从业年限": "yearsOfExperience", "years of experience": "yearsOfExperience",
	"教育": "education", "教育经历": "education", "教育背景": "education", "education": "education", "educational background": "education",
	"工作经历": "workExperience", "工作经验": "workExperience", "work experience": "workExperience", "professional experience": "workExperience", "employment history": "workExperience", "experience": "workExperience",
	"项目经历": "projects", "项目经验": "projects", "projects": "projects", "project experience": "projects",
	"技能": "skills", "专业技能": "skills", "技能清单": "skills", "skills": "skills", "technical skills": "skills",
	"自我评价": "stop", "个人简介": "stop", "个人信息": "stop", "求职意向": "stop", "summary": "stop", "profile": "stop", "references": "stop",
	"年龄": "stop", "性别": "stop", "出生日期": "stop", "民族": "stop", "婚姻状况": "stop", "宗教": "stop", "age": "stop", "gender": "stop", "date of birth": "stop", "marital status": "stop", "religion": "stop", "ethnicity": "stop",
}

func extractResume(sections []documentparser.Section) (ResumeFields, []resumeEvidence) {
	var fields ResumeFields
	var evidence []resumeEvidence
	var active string
	for sectionNo, section := range sections {
		for lineNo, raw := range strings.Split(section.Text, "\n") {
			line := strings.TrimSpace(raw)
			length := len([]rune(line))
			if length == 0 || length > 640 {
				continue
			}
			field, value := resumeLine(line)
			switch field {
			case "stop":
				active = ""
				continue
			case "education", "workExperience", "projects", "skills":
				active = field
			case "":
				field, value = active, line
				// PDF and DOCX often put an unlabeled email directly in the
				// header. Require an email-only line to avoid pulling references.
				if active == "" && resumeEmail.FindString(line) == line {
					field = "email"
				}
			}
			if applyResumeFact(&fields, field, value) {
				evidence = append(evidence, resumeEvidence{Field: field, Section: sectionNo + 1, Line: lineNo + 1, Page: section.Page, Quote: line})
			}
		}
	}
	return fields, evidence
}

func resumeLine(line string) (field, value string) {
	label := line
	if i := strings.IndexAny(line, ":：\t"); i >= 0 {
		_, separator := utf8.DecodeRuneInString(line[i:])
		label, value = line[:i], strings.TrimSpace(line[i+separator:])
	}
	label = strings.ToLower(strings.Join(strings.Fields(strings.Trim(label, " -*#")), " "))
	return resumeLabels[label], value
}

func applyResumeFact(out *ResumeFields, field, value string) bool {
	if value == "" {
		return false
	}
	switch field {
	case "name":
		if out.Name == "" && len([]rune(value)) <= 80 && strings.IndexFunc(value, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsSpace(r) && !strings.ContainsRune("·.'’-", r)
		}) < 0 {
			out.Name = value
			return true
		}
	case "email":
		if out.Email == "" && len(value) <= 254 && resumeEmail.FindString(value) == value {
			out.Email = value
			return true
		}
	case "phone":
		if out.Phone == "" && resumePhone.MatchString(value) {
			digits := 0
			for _, r := range value {
				if r >= '0' && r <= '9' {
					digits++
				}
			}
			if digits >= 7 && digits <= 15 {
				out.Phone = value
				return true
			}
		}
	case "yearsOfExperience":
		if match := resumeYears.FindStringSubmatch(value); out.Years == nil && len(match) == 2 {
			if years, err := strconv.ParseFloat(match[1], 64); err == nil && years <= 80 {
				out.Years = &years
				return true
			}
		}
	case "education":
		return appendResumeFact(&out.Education, value, 12)
	case "workExperience":
		return appendResumeFact(&out.Employment, value, 36)
	case "projects":
		return appendResumeFact(&out.Projects, value, 36)
	case "skills":
		added := false
		for _, skill := range strings.FieldsFunc(value, func(r rune) bool { return strings.ContainsRune(",，、;；|\t", r) }) {
			if skill = strings.TrimSpace(skill); len([]rune(skill)) <= 100 && appendResumeFact(&out.Skills, skill, 48) {
				added = true
			}
		}
		return added
	}
	return false
}

func appendResumeFact(output *[]string, value string, limit int) bool {
	if value == "" || len(*output) >= limit {
		return false
	}
	for _, existing := range *output {
		if existing == value {
			return false
		}
	}
	*output = append(*output, value)
	return true
}
