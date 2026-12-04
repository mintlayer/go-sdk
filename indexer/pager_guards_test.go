// Copyright (c) 2026 Mintlayer Institutional FZCO
// Contact: hello@mintlayer.org
//
// Use of this source code is governed by an MIT license
// that can be found in the LICENSE file.

package indexer_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mintlayer/go-sdk/indexer"
)

// rawPagerServer serves an exact raw body for every /pool request. The
// handler receives the request's cursor query value through serve, which
// writes the response body.
func rawPagerServer(t *testing.T, serve func(w io.Writer, cursor string)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		serve(w, r.URL.Query().Get("cursor"))
	}))
}

// poolEnvelope wraps one pool item with the given next cursor.
func poolEnvelope(next string) string {
	if next == "" {
		return `{"items":[{}],"next_cursor":null}`
	}
	return fmt.Sprintf(`{"items":[{}],"next_cursor":%q}`, next)
}

// TestPagerContinuationBareArrayRejected pins the hostile-server guard: a
// bare JSON array in answer to a continuation request (cursor present) is a
// protocol violation — accepting it would silently truncate the walk, because
// a bare array carries no next cursor.
func TestPagerContinuationBareArrayRejected(t *testing.T) {
	srv := rawPagerServer(t, func(w io.Writer, cursor string) {
		if cursor == "" {
			_, _ = io.WriteString(w, poolEnvelope("c2")) // first page: envelope, walk continues
			return
		}
		_, _ = io.WriteString(w, `[{}]`) // continuation: hostile bare array
	})
	defer srv.Close()

	c := indexer.New(srv.URL)
	pager := indexer.PoolsPager(c)
	_, err := pager.NextPage(context.Background())
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	_, err = pager.NextPage(context.Background())
	if err == nil {
		t.Fatal("expected error for bare array on continuation page, got nil")
	}
	var reqErr *indexer.RequestError
	if !errors.As(err, &reqErr) {
		t.Fatalf("expected *RequestError, got %T: %v", err, err)
	}
}

// TestPagerFirstPageBareArrayAccepted pins the legacy compatibility: a bare
// array in answer to the first (cursor-less) request is the pre-1.4.1 shape
// and must still work, ending the walk (a bare array carries no next cursor).
func TestPagerFirstPageBareArrayAccepted(t *testing.T) {
	srv := rawPagerServer(t, func(w io.Writer, cursor string) {
		_, _ = io.WriteString(w, `[{"pool_id":"p1"},{"pool_id":"p2"}]`)
	})
	defer srv.Close()

	c := indexer.New(srv.URL)
	pager := indexer.PoolsPager(c)
	var ids []string
	err := pager.Walk(context.Background(), func(p indexer.Pool) bool {
		ids = append(ids, p.PoolID)
		return true
	})
	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	if len(ids) != 2 || ids[0] != "p1" || ids[1] != "p2" {
		t.Fatalf("unexpected items: %v", ids)
	}
}

// TestPagerCyclingCursorsBounded pins the walk budget: a hostile server that
// keeps issuing a non-empty next cursor must end the walk with
// ErrWalkLimitExceeded instead of freezing the embedding application in an
// infinite loop.
func TestPagerCyclingCursorsBounded(t *testing.T) {
	pagesServed := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pagesServed++
		cursor := r.URL.Query().Get("cursor")
		v := 0
		if cursor != "" {
			_, _ = fmt.Sscanf(cursor, "c%d", &v)
		}
		n := v + 1 // always advance: c0 -> c1 -> c2 -> ... distinct cursors forever
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, poolEnvelope(fmt.Sprintf("c%d", n)))
	}))
	defer srv.Close()

	c := indexer.New(srv.URL)
	pager := indexer.PoolsPager(c, indexer.WithMaxWalkPages(5))
	err := pager.Walk(context.Background(), func(indexer.Pool) bool { return true })
	if !errors.Is(err, indexer.ErrWalkLimitExceeded) {
		t.Fatalf("expected ErrWalkLimitExceeded, got: %v", err)
	}
	// The budget branch (not the same-cursor guard) must be what stopped the
	// walk: the server saw exactly maxWalkPages page requests, every cursor
	// distinct.
	if pagesServed != 5 {
		t.Fatalf("expected exactly 5 pages served before the budget tripped, got %d", pagesServed)
	}
}

// TestPagerSameCursorReissuedBounded pins the non-advancing-cursor guard: a
// server re-issuing the exact cursor it was just handed cannot make progress
// and must fail the walk immediately.
func TestPagerSameCursorReissuedBounded(t *testing.T) {
	srv := rawPagerServer(t, func(w io.Writer, cursor string) {
		_, _ = io.WriteString(w, poolEnvelope("same"))
	})
	defer srv.Close()

	c := indexer.New(srv.URL)
	pager := indexer.PoolsPager(c, indexer.WithMaxWalkPages(100))
	_, err := pager.NextPage(context.Background())
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	_, err = pager.NextPage(context.Background())
	if !errors.Is(err, indexer.ErrWalkLimitExceeded) {
		t.Fatalf("expected ErrWalkLimitExceeded for re-issued cursor, got: %v", err)
	}
}

// TestPagerHonestMultiPageWalkWithinLimit pins that the budget does not
// disturb an honest walk that terminates inside it.
func TestPagerHonestMultiPageWalkWithinLimit(t *testing.T) {
	srv := rawPagerServer(t, func(w io.Writer, cursor string) {
		switch cursor {
		case "":
			_, _ = io.WriteString(w, poolEnvelope("c2"))
		case "c2":
			_, _ = io.WriteString(w, poolEnvelope("c3"))
		default:
			_, _ = io.WriteString(w, poolEnvelope(""))
		}
	})
	defer srv.Close()

	c := indexer.New(srv.URL)
	pager := indexer.PoolsPager(c, indexer.WithMaxWalkPages(10))
	count := 0
	err := pager.Walk(context.Background(), func(indexer.Pool) bool {
		count++
		return true
	})
	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	if count != 3 {
		t.Fatalf("expected 3 items across 3 pages, got %d", count)
	}
}

// TestWithMaxWalkPagesValidation pins the option validation.
func TestWithMaxWalkPagesValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, poolEnvelope(""))
	}))
	defer srv.Close()

	c := indexer.New(srv.URL)
	pager := indexer.PoolsPager(c, indexer.WithMaxWalkPages(0))
	_, err := pager.NextPage(context.Background())
	if err == nil || !strings.Contains(err.Error(), "WithMaxWalkPages") {
		t.Fatalf("expected validation error naming WithMaxWalkPages, got: %v", err)
	}
}
