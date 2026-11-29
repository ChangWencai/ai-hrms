package recruitment

import (
	"fmt"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/ids"
)

func TestListOffersIsBoundedAndScoped(t *testing.T) {
	s, ctx := newTestService(t)
	db := s.store.DB()
	const applicationID = 80
	if err := db.Create(&Application{TenantID: testTenantID, ID: applicationID, ApplicationNo: "APP-80"}).Error; err != nil {
		t.Fatal(err)
	}
	createdAt := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	records := make([]Offer, 0, applicationOffersLimit+4)
	for id := 1; id <= applicationOffersLimit+2; id++ {
		records = append(records, Offer{TenantID: testTenantID, ID: uint64(id), ApplicationID: applicationID,
			OfferNo: fmt.Sprintf("OFFER-%d", id), CreatedAt: createdAt})
	}
	// Newer rows in another tenant or application must not displace results.
	records = append(records,
		Offer{TenantID: testTenantID + 1, ID: 100, ApplicationID: applicationID, OfferNo: "FOREIGN", CreatedAt: createdAt.Add(time.Hour)},
		Offer{TenantID: testTenantID, ID: 101, ApplicationID: applicationID + 1, OfferNo: "OTHER-APP", CreatedAt: createdAt.Add(time.Hour)},
	)
	if err := db.Create(&records).Error; err != nil {
		t.Fatal(err)
	}
	items, err := s.ListOffers(ctx, applicationID)
	if err != nil || len(items) != applicationOffersLimit {
		t.Fatalf("list returned %d items: %v", len(items), err)
	}
	for index, item := range items {
		if want := ids.Encode(ids.Offer, uint64(applicationOffersLimit+2-index)); item.OfferID != want {
			t.Fatalf("offer at index %d = %s, want %s", index, item.OfferID, want)
		}
	}
}
