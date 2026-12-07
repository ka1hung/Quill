package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"quill/internal/driver"
	_ "quill/internal/driver/sqlite"
)

type recorder struct {
	mu     sync.Mutex
	events []any
	done   chan DoneEvent
}

func newRecorder() *recorder { return &recorder{done: make(chan DoneEvent, 4)} }

func (r *recorder) Emit(name string, data any) {
	r.mu.Lock()
	r.events = append(r.events, data)
	r.mu.Unlock()
	if d, ok := data.(DoneEvent); ok {
		r.done <- d
	}
}

func (r *recorder) wait(t *testing.T) DoneEvent {
	t.Helper()
	select {
	case d := <-r.done:
		return d
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for done")
	}
	return DoneEvent{}
}

func (r *recorder) messages() []driver.Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []driver.Message
	for _, e := range r.events {
		if m, ok := e.(MessageEvent); ok {
			out = append(out, m.Message)
		}
	}
	return out
}

func (r *recorder) lastRows(index int) RowsEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	var last RowsEvent
	for _, e := range r.events {
		if ev, ok := e.(RowsEvent); ok && ev.Index == index {
			last = ev
		}
	}
	return last
}

func setup(t *testing.T) (*QueryService, *recorder) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "q.db")
	os.WriteFile(path, nil, 0o644)
	rec := newRecorder()
	s := NewQueryService(rec)
	t.Cleanup(func() { s.ServiceShutdown() })
	if _, err := s.OpenFile(context.Background(), "w1", path, false); err != nil {
		t.Fatal(err)
	}
	return s, rec
}

func runSQL(t *testing.T, s *QueryService, rec *recorder, sql string, baseLine int) (string, DoneEvent) {
	t.Helper()
	id, err := s.Execute("w1", sql, baseLine)
	if err != nil {
		t.Fatal(err)
	}
	return id, rec.wait(t)
}

func TestExecuteMultipleResultSets(t *testing.T) {
	s, rec := setup(t)
	id, done := runSQL(t, s, rec, "CREATE TABLE t(a INTEGER, b TEXT);\nINSERT INTO t VALUES (1,'x'),(2,'y');\nSELECT * FROM t;\nSELECT count(*) FROM t;", 1)
	if done.HasErrors || done.Canceled {
		t.Fatalf("done: %+v", done)
	}
	if done.RowCount != 2+2+1 {
		t.Fatalf("rowcount %d", done.RowCount)
	}
	rows, err := s.FetchRows("w1", id, 0, 0, 100)
	if err != nil || len(rows) != 2 || rows[1][1] != "y" {
		t.Fatalf("fetch: %v %v", rows, err)
	}
	rows, _ = s.FetchRows("w1", id, 1, 0, 100)
	if rows[0][0] != int64(2) {
		t.Fatalf("count: %v", rows)
	}
	if ev := rec.lastRows(0); !ev.Done || ev.Available != 2 {
		t.Fatalf("rows event %+v", ev)
	}
	msgs := rec.messages()
	if !strings.HasPrefix(msgs[len(msgs)-1].Text, "完成時間") {
		t.Fatalf("last message %q", msgs[len(msgs)-1].Text)
	}
}

func TestCommandsCompleted(t *testing.T) {
	s, rec := setup(t)
	runSQL(t, s, rec, "CREATE TABLE t(a)", 1)
	if msgs := rec.messages(); msgs[0].Text != "命令已順利完成。" {
		t.Fatalf("msgs %+v", msgs)
	}
}

func TestErrorLineAndContinue(t *testing.T) {
	s, rec := setup(t)
	_, done := runSQL(t, s, rec, "SELECT 1;\nSELECT * FROM nope;\nSELECT 2;", 10)
	if !done.HasErrors {
		t.Fatal("expected error")
	}
	var errMsg *driver.Message
	results := 0
	for _, m := range rec.messages() {
		if m.Kind == driver.MsgError {
			errMsg = &m
		}
		if m.Kind == driver.MsgRowsAffected {
			results++
		}
	}
	if errMsg == nil || errMsg.Line != 11 || !strings.Contains(errMsg.Text, "nope") {
		t.Fatalf("error msg %+v", errMsg)
	}
	if results != 2 {
		t.Fatalf("execution should continue after error; got %d result messages", results)
	}
}

func TestRowCapAndPaging(t *testing.T) {
	s, rec := setup(t)
	s.SetMaxRows(2000)
	id, done := runSQL(t, s, rec,
		"WITH RECURSIVE c(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM c WHERE n < 5000) SELECT n FROM c", 1)
	ev := rec.lastRows(0)
	if ev.Available != 2000 || ev.Total != 5000 || !ev.Done {
		t.Fatalf("rows event %+v", ev)
	}
	if done.RowCount != 5000 {
		t.Fatalf("rowcount %d", done.RowCount)
	}
	warned := false
	for _, m := range rec.messages() {
		warned = warned || m.Kind == driver.MsgWarning
	}
	if !warned {
		t.Fatal("expected cap warning")
	}
	page, _ := s.FetchRows("w1", id, 0, 1990, 100)
	if len(page) != 10 || page[0][0] != int64(1991) {
		t.Fatalf("page: len=%d first=%v", len(page), page[0])
	}
	if _, err := s.FetchRows("w1", "stale", 0, 0, 10); err == nil {
		t.Fatal("stale run should fail")
	}
}

func TestCancelAndBusy(t *testing.T) {
	s, rec := setup(t)
	if _, err := s.Execute("w1", "WITH RECURSIVE c(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM c) SELECT count(*) FROM c", 1); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if _, err := s.Execute("w1", "SELECT 1", 1); err == nil {
		t.Fatal("second Execute while running should fail")
	}
	s.Cancel("w1")
	done := rec.wait(t)
	if !done.Canceled {
		t.Fatalf("done %+v", done)
	}
	// 取消後可再執行
	_, done = runSQL(t, s, rec, "SELECT 1", 1)
	if done.Canceled || done.HasErrors {
		t.Fatalf("after cancel %+v", done)
	}
}

func TestNotConnected(t *testing.T) {
	s := NewQueryService(newRecorder())
	_, err := s.Execute("nope", "SELECT 1", 1)
	var ue *driver.Error
	if !errors.As(err, &ue) {
		t.Fatalf("want user error, got %v", err)
	}
}

func TestClientStats(t *testing.T) {
	s, rec := setup(t)
	_, done := runSQL(t, s, rec, "CREATE TABLE t(a INTEGER);\nINSERT INTO t VALUES (1),(2),(3);\nUPDATE t SET a = a + 1 WHERE a > 1;\nSELECT * FROM t;", 1)
	st := done.Stats
	if st.Verbs != (driver.VerbCounts{Select: 1, Insert: 1, Update: 1}) {
		t.Fatalf("verbs %+v", st.Verbs)
	}
	if st.RowsAffected != 3+2 || st.RowsReturned != 3 || st.RoundTrips != 4 {
		t.Fatalf("stats %+v", st)
	}
	if st.Total <= 0 || st.ServerWait+st.ClientProcessing != st.Total {
		t.Fatalf("times %+v", st)
	}
}

func TestQueryOptionsTimeoutAndNoCount(t *testing.T) {
	s, rec := setup(t)
	ctx := context.Background()
	if o, err := s.QueryOptions("w1"); err != nil || o.LockTimeoutMs != -1 {
		t.Fatalf("default %+v %v", o, err)
	}
	if err := s.SetQueryOptions(ctx, "w1", driver.QueryOptions{IsolationLevel: "DROP TABLE x"}); err == nil {
		t.Fatal("invalid isolation accepted")
	}
	if err := s.SetQueryOptions(ctx, "w1", driver.QueryOptions{NoCount: true, ExecTimeoutSec: 1, LockTimeoutMs: -1}); err != nil {
		t.Fatal(err)
	}
	_, done := runSQL(t, s, rec, "CREATE TABLE t(a); INSERT INTO t VALUES (1);", 1)
	for _, m := range rec.messages() {
		if m.Kind == driver.MsgRowsAffected {
			t.Fatalf("NOCOUNT 仍回報影響列數: %+v", m)
		}
	}
	if done.HasErrors {
		t.Fatalf("done %+v", done)
	}
	// 跑超過 1 秒的查詢：逾時中止
	_, done = runSQL(t, s, rec, "WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM c) SELECT count(*) FROM c;", 1)
	if !done.Canceled {
		t.Fatalf("expected timeout, got %+v", done)
	}
	found := false
	for _, m := range rec.messages() {
		found = found || m.Code == "execTimeout"
	}
	if !found {
		t.Fatal("no execTimeout message")
	}
}
