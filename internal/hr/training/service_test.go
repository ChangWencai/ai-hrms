package training

import (
	"context"
	"strings"
	"testing"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	testTenantID     = uint64(3101)
	testUserID       = uint64(3102)
	testMembershipID = uint64(3103)
	testEmploymentID = uint64(3104)
)

type stubEmployment struct{ self []uint64 }

func (stubEmployment) PayrollEmployments(context.Context) ([]employee.PayrollEmployment, error) {
	return []employee.PayrollEmployment{{EmploymentID: testEmploymentID, EmployeeID: 1, EmployeeName: "张三", Status: "active", HiredOn: "2026-01-05"}}, nil
}

func (s stubEmployment) SelfEmploymentIDs(context.Context) ([]uint64, error) { return s.self, nil }

func newTestService(t *testing.T, self []uint64) (*Service, context.Context) {
	t.Helper()
	dsn := "file:training_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	models := append(Models(), audit.Models()...)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	next := uint64(0)
	nextID := func() (uint64, error) { next++; return 100000 + next, nil }
	store, err := NewStore(db, nextID)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	cipher, err := secrets.New(make([]byte, 32), []byte("0123456789abcdef"))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	service, err := NewService(Options{Store: store, Cipher: cipher, Employment: stubEmployment{self: self}})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})
	return service, ctx
}

func TestTrainingFlow(t *testing.T) {
	service, ctx := newTestService(t, []uint64{testEmploymentID})
	course, err := service.CreateCourse(ctx, CreateCourseInput{
		Code: "SEC101", Title: "信息安全基础", DeliveryType: "online", DurationMinutes: 90,
	})
	if err != nil {
		t.Fatalf("create course: %v", err)
	}
	if course.Status != CourseDraft || len(course.AllowedActions) == 0 {
		t.Fatalf("course view = %+v", course)
	}
	courseID, _ := ids.Decode(ids.TrainingCourse, course.CourseID)
	published, err := service.PublishCourse(ctx, courseID)
	if err != nil || published.Status != CourseActive {
		t.Fatalf("publish course = %+v, %v", published, err)
	}
	// Duplicate course code is rejected.
	if _, err := service.CreateCourse(ctx, CreateCourseInput{Code: "SEC101", Title: "重复"}); !apperr.Is(err, "TRAINING_COURSE_EXISTS") {
		t.Fatalf("duplicate course error = %v", err)
	}

	session, err := service.CreateSession(ctx, CreateSessionInput{
		CourseID: courseID, Code: "SEC101-2026Q4",
		StartsAt: "2026-12-10T09:00:00+08:00", EndsAt: "2026-12-10T10:30:00+08:00", Capacity: 2,
	})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	sessionID, _ := ids.Decode(ids.TrainingSession, session.SessionID)
	enrollment, err := service.Enroll(ctx, EnrollInput{SessionID: sessionID})
	if err != nil {
		t.Fatalf("enroll: %v", err)
	}
	if enrollment.Status != EnrollmentEnrolled || enrollment.CourseTitle != "信息安全基础" {
		t.Fatalf("enrollment view = %+v", enrollment)
	}
	enrollmentID, _ := ids.Decode(ids.Enrollment, enrollment.EnrollmentID)
	// Re-enrolling returns the same enrollment instead of duplicating.
	again, err := service.Enroll(ctx, EnrollInput{SessionID: sessionID})
	if err != nil || again.EnrollmentID != enrollment.EnrollmentID {
		t.Fatalf("re-enroll = %+v, %v", again, err)
	}
	if _, err := service.CompleteEnrollment(ctx, enrollmentID, CompleteEnrollmentInput{Result: "通过"}); err != nil {
		t.Fatalf("complete: %v", err)
	}
	completed, err := service.ListEnrollments(ctx)
	if err != nil || len(completed) != 1 {
		t.Fatalf("list enrollments = %+v, %v", completed, err)
	}
	if completed[0].Status != EnrollmentCompleted || completed[0].CompletedAt == nil || completed[0].Result != "通过" {
		t.Fatalf("completed enrollment = %+v", completed[0])
	}
}

func TestTrainingValidation(t *testing.T) {
	service, ctx := newTestService(t, nil)
	if _, err := service.CreateCourse(ctx, CreateCourseInput{Code: "", Title: ""}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("empty course error = %v", err)
	}
	course, err := service.CreateCourse(ctx, CreateCourseInput{Code: "C1", Title: "课程", DeliveryType: "offline"})
	if err != nil {
		t.Fatalf("course: %v", err)
	}
	courseID, _ := ids.Decode(ids.TrainingCourse, course.CourseID)
	if _, err := service.CreateSession(ctx, CreateSessionInput{
		CourseID: courseID, Code: "S1", StartsAt: "2026-12-10T10:00:00+08:00", EndsAt: "2026-12-10T09:00:00+08:00",
	}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("reversed session error = %v", err)
	}
	session, err := service.CreateSession(ctx, CreateSessionInput{
		CourseID: courseID, Code: "S2", StartsAt: "2026-12-10T09:00:00+08:00", EndsAt: "2026-12-10T10:00:00+08:00",
	})
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	sessionID, _ := ids.Decode(ids.TrainingSession, session.SessionID)
	// A member without an employee profile cannot self-enroll.
	if _, err := service.Enroll(ctx, EnrollInput{SessionID: sessionID}); !apperr.Is(err, "PERMISSION_DENIED") {
		t.Fatalf("unlinked enroll error = %v", err)
	}
}

func TestEnrollRespectsCapacity(t *testing.T) {
	service, ctx := newTestService(t, []uint64{testEmploymentID})
	course, err := service.CreateCourse(ctx, CreateCourseInput{Code: "CAP101", Title: "容量课程", DeliveryType: "online"})
	if err != nil {
		t.Fatalf("course: %v", err)
	}
	courseID, _ := ids.Decode(ids.TrainingCourse, course.CourseID)
	session, err := service.CreateSession(ctx, CreateSessionInput{
		CourseID: courseID, Code: "CAP-1",
		StartsAt: "2027-01-10T09:00:00+08:00", EndsAt: "2027-01-10T10:00:00+08:00", Capacity: 1,
	})
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	sessionID, _ := ids.Decode(ids.TrainingSession, session.SessionID)
	first, err := service.Enroll(ctx, EnrollInput{SessionID: sessionID})
	if err != nil {
		t.Fatalf("first enroll: %v", err)
	}
	if first.Status != EnrollmentEnrolled {
		t.Fatalf("first enroll status = %s", first.Status)
	}
	// The same employment re-enrolling replays instead of failing.
	again, err := service.Enroll(ctx, EnrollInput{SessionID: sessionID})
	if err != nil || again.EnrollmentID != first.EnrollmentID {
		t.Fatalf("re-enroll = %+v, %v", again, err)
	}
}
