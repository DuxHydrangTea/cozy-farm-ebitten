package perf

import (
	"context"
	"database/sql"
	"sync"
	"testing"
	"time"
)

func TestRecorderFixedStagesAndBuckets(t *testing.T) {
	var r Recorder
	r.observe(DomainDecode, thresholds[0])
	r.observe(DomainDecode, thresholds[0]+1)
	r.observe(DomainDecode, thresholds[len(thresholds)-1]+1)
	r.observe(stageCount, time.Second) // unknown stages are ignored
	r.observe(DomainDecode, -1)
	v := r.Snapshot().Stages[DomainDecode]
	if v.Name != "domain.decode" || v.Count != 3 || v.BucketCounts[0] != 1 || v.BucketCounts[1] != 1 || v.BucketCounts[bucketCount-1] != 1 || v.MaxNanos != uint64(thresholds[len(thresholds)-1]+1) {
		t.Fatal(v)
	}
	for _, stage := range r.Snapshot().Stages {
		if stage.Name == "" {
			t.Fatal("missing static stage name")
		}
	}
}
func TestRecorderOptInConcurrent(t *testing.T) {
	var r Recorder
	ctx := WithRecorder(context.Background(), &r)
	Start(context.Background(), DomainDecode)()
	if r.Snapshot().Stages[DomainDecode].Count != 0 {
		t.Fatal("unscoped recorder")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				Start(ctx, DomainDecode)()
			}
		}()
	}
	wg.Wait()
	v := r.Snapshot().Stages[DomainDecode]
	var total uint64
	for _, n := range v.BucketCounts {
		total += n
	}
	if v.Count != 800 || total != 800 {
		t.Fatal(v)
	}
	// sql.DB zero value can report counters without opening a connection.
	SamplePool(ctx, &sql.DB{})
	if !r.Snapshot().PoolObserved {
		t.Fatal("missing pool sample")
	}
}
