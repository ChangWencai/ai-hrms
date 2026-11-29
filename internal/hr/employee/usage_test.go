package employee

import (
	"testing"
	"time"
)

func TestCountActiveEmployeesDeduplicatesCurrentEmploymentByTenant(t *testing.T) {
	s, ctx := newTestService(t)
	asOf := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	past, future := asOf.AddDate(0, 0, -1), asOf.AddDate(0, 0, 1)
	for _, person := range []Employee{
		{TenantID: 101, ID: 1}, {TenantID: 101, ID: 2}, {TenantID: 101, ID: 3},
		{TenantID: 101, ID: 4}, {TenantID: 101, ID: 5, Status: "archived", ArchivedAt: &past},
		{TenantID: 101, ID: 6}, {TenantID: 102, ID: 1}, {TenantID: 102, ID: 7},
	} {
		if err := s.store.db.Create(&person).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i, record := range []Employment{
		{TenantID: 101, EmployeeID: 1, Status: EmploymentActive, HiredOn: past},
		{TenantID: 101, EmployeeID: 1, Status: EmploymentLeaving, HiredOn: past},
		{TenantID: 101, EmployeeID: 2, Status: EmploymentProbation, HiredOn: past},
		{TenantID: 101, EmployeeID: 3, Status: EmploymentPending, HiredOn: past},
		{TenantID: 101, EmployeeID: 4, Status: EmploymentTerminated, HiredOn: past},
		{TenantID: 101, EmployeeID: 5, Status: EmploymentActive, HiredOn: past},
		{TenantID: 101, EmployeeID: 6, Status: EmploymentActive, HiredOn: future},
		{TenantID: 101, EmployeeID: 7, Status: EmploymentActive, HiredOn: past}, // A different tenant's person cannot satisfy the join.
		{TenantID: 102, EmployeeID: 1, Status: EmploymentActive, HiredOn: past},
	} {
		record.ID, record.EmploymentNo = uint64(i+1), string(rune('A'+i))
		if err := s.store.db.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[uint64]int64{101: 2, 102: 1, 103: 0} {
		if got, err := s.CountActiveEmployees(ctx, id, asOf); err != nil || got != want {
			t.Errorf("tenant %d: seats = %d, %v; want %d", id, got, err, want)
		}
	}
}
