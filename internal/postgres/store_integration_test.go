package postgres

import (
	"context"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/Amir-Hossein-shamsi/JobRelay/internal/jobs"
	"github.com/google/uuid"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is required for postgres integration tests")
	}
	store, err := Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	return store
}

func TestConcurrentIdempotentInsertCreatesOneJob(t *testing.T) {
	store := testStore(t)
	req, err := jobs.NormalizeRequest("sales_report", "1404-10-01", "1404-10-02")
	if err != nil {
		t.Fatal(err)
	}
	key := "concurrent-" + uuid.NewString()
	hash := jobs.HashRequest(req)

	var wg sync.WaitGroup
	ids := make(chan uuid.UUID, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			job, _, err := store.InsertJobWithOutbox(context.Background(), "store-a", key, req, hash, 1000)
			if err != nil {
				errs <- err
				return
			}
			ids <- job.ID
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var first uuid.UUID
	for id := range ids {
		if first == uuid.Nil {
			first = id
			continue
		}
		if id != first {
			t.Fatalf("got two job ids %s and %s", first, id)
		}
	}
}

func TestStaleTokenCannotCompleteJob(t *testing.T) {
	store := testStore(t)
	req, err := jobs.NormalizeRequest("sales_report", "1404-10-01", "1404-10-02")
	if err != nil {
		t.Fatal(err)
	}
	job, _, err := store.InsertJobWithOutbox(context.Background(), "store-a", "stale-"+uuid.NewString(), req, jobs.HashRequest(req), 1000)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := store.ClaimJob(context.Background(), job.ID, 1, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteJob(context.Background(), job.ID, uuid.New(), "nope"); err != ErrStaleLease {
		t.Fatalf("stale complete err = %v, want ErrStaleLease", err)
	}
	if err := store.CompleteJob(context.Background(), job.ID, claim.Token, "ok,csv"); err != nil {
		t.Fatal(err)
	}
	n, err := store.CountResults(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("results = %d, want 1", n)
	}
}

func TestBacklogCapRejectsNewJobs(t *testing.T) {
	store := testStore(t)
	req, err := jobs.NormalizeRequest("sales_report", "1404-10-01", "1404-10-02")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = store.InsertJobWithOutbox(context.Background(), "store-a", "cap-a-"+uuid.NewString(), req, jobs.HashRequest(req), 1)
	if err != nil && err != ErrBacklogFull {
		t.Fatal(err)
	}
	_, _, err = store.InsertJobWithOutbox(context.Background(), "store-a", "cap-b-"+uuid.NewString(), req, jobs.HashRequest(req), 1)
	if err != ErrBacklogFull {
		t.Fatalf("second insert err = %v, want ErrBacklogFull", err)
	}
}

func TestListJobsForStoreIsScopedAndPaginated(t *testing.T) {
	store := testStore(t)
	req, err := jobs.NormalizeRequest("sales_report", "1404-10-01", "1404-10-02")
	if err != nil {
		t.Fatal(err)
	}
	prefix := "list-" + uuid.NewString()
	var firstA uuid.UUID
	for i := 0; i < 3; i++ {
		job, _, err := store.InsertJobWithOutbox(context.Background(), "store-a", prefix+"-a-"+strconv.Itoa(i), req, jobs.HashRequest(req), 10000)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstA = job.ID
		}
		time.Sleep(2 * time.Millisecond)
	}
	other, _, err := store.InsertJobWithOutbox(context.Background(), "store-b", prefix+"-b", req, jobs.HashRequest(req), 10000)
	if err != nil {
		t.Fatal(err)
	}

	page, err := store.ListJobsForStore(context.Background(), "store-a", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 2 {
		t.Fatalf("page size = %d, want 2", len(page))
	}
	for _, job := range page {
		if job.StoreID != "store-a" {
			t.Fatalf("listed store %s", job.StoreID)
		}
		if job.ID == other.ID {
			t.Fatal("store-a list included store-b job")
		}
	}
	if page[0].CreatedAt.Before(page[1].CreatedAt) {
		t.Fatal("jobs are not newest first")
	}

	next, err := store.ListJobsForStore(context.Background(), "store-a", 2, &JobCursor{CreatedAt: page[1].CreatedAt, ID: page[1].ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(next) == 0 {
		t.Fatal("expected a second page")
	}
	if next[0].ID == page[0].ID || next[0].ID == page[1].ID {
		t.Fatal("cursor page repeated an earlier job")
	}

	if _, err := store.GetJobForStore(context.Background(), "store-b", firstA); err != ErrNotFound {
		t.Fatalf("cross-store get err = %v, want ErrNotFound", err)
	}
}
