package config

import (
	"encoding/base64"
	"testing"
)

// TestNodeIDsDifferPerProcess guards the Snowflake node id: the API and the worker
// must not share it, otherwise two processes can mint identical primary keys in
// the same millisecond and inserts fail with duplicate-key errors.
func TestNodeIDsDifferPerProcess(t *testing.T) {
	t.Setenv("HR_JWT_SIGNING_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("HR_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("HR_LOOKUP_HMAC_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("HR_DB_DRIVER", DriverSQLite)
	t.Setenv("HR_CACHE_DRIVER", DriverMemory)
	t.Setenv("HR_BROKER_DRIVER", DriverMemory)
	t.Setenv("HR_NODE_ID", "")
	t.Setenv("HR_WORKER_NODE_ID", "")

	api, err := FromEnvironment(false)
	if err != nil {
		t.Fatalf("api config: %v", err)
	}
	worker, err := FromEnvironment(true)
	if err != nil {
		t.Fatalf("worker config: %v", err)
	}
	if api.NodeID == worker.NodeID {
		t.Fatalf("api and worker share node id %d", api.NodeID)
	}
	if api.NodeID != 1 || worker.NodeID != 2 {
		t.Fatalf("default node ids = %d/%d, want 1/2", api.NodeID, worker.NodeID)
	}

	// Explicit values win, so orchestrators can assign ids per replica.
	t.Setenv("HR_NODE_ID", "7")
	t.Setenv("HR_WORKER_NODE_ID", "8")
	api, err = FromEnvironment(false)
	if err != nil {
		t.Fatalf("api config: %v", err)
	}
	worker, err = FromEnvironment(true)
	if err != nil {
		t.Fatalf("worker config: %v", err)
	}
	if api.NodeID != 7 || worker.NodeID != 8 {
		t.Fatalf("configured node ids = %d/%d, want 7/8", api.NodeID, worker.NodeID)
	}
}

func TestPodOrdinalsReserveDistinctSnowflakeRanges(t *testing.T) {
	t.Setenv("HR_NODE_ID", "90")
	t.Setenv("HR_WORKER_NODE_ID", "90")
	t.Setenv("HR_POD_ORDINAL", "7")
	api, apiErr := nodeIDFromEnvironment(false)
	worker, workerErr := nodeIDFromEnvironment(true)
	if apiErr != nil || workerErr != nil || api != 7 || worker != 519 {
		t.Fatalf("ordinal node IDs = %d/%d (%v/%v)", api, worker, apiErr, workerErr)
	}
	t.Setenv("HR_POD_ORDINAL", "512")
	if _, err := nodeIDFromEnvironment(false); err == nil {
		t.Fatal("out-of-range ordinal overlaps worker range")
	}
}
