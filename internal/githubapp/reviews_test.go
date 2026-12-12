// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package githubapp

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestFetchPR(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	c := newTestClient(t, f, keyPEM)

	pr, err := c.FetchPR(testCtx(), "gigawhat", "repo", 7)
	if err != nil {
		t.Fatalf("FetchPR: %v", err)
	}
	if pr.Number != 7 {
		t.Errorf("Number = %d, want 7", pr.Number)
	}
	if pr.Title != "Fix bug" || pr.State != "open" || pr.Draft {
		t.Errorf("title/state/draft = %q/%q/%v, want Fix bug/open/false", pr.Title, pr.State, pr.Draft)
	}
	if pr.Author.Login != "gigawhat" || pr.Author.ID != 1088644 {
		t.Errorf("Author = %+v, want gigawhat/1088644", pr.Author)
	}
	if pr.HeadSHA != "353cbb768b081f963302ca61b0fd359a45a64f37" {
		t.Errorf("HeadSHA = %q, want the 40-hex head SHA", pr.HeadSHA)
	}
	if pr.URL != "https://github.com/gigawhat/repo/pull/7" {
		t.Errorf("URL = %q, want the html_url", pr.URL)
	}
	// Installation-token credential, not the user token or an App JWT.
	reqs := f.requests("/repos/gigawhat/repo/pulls/7")
	if len(reqs) != 1 || !strings.HasPrefix(reqs[0].auth, "ghs_test_") {
		t.Errorf("PR auth = %+v, want the installation token", reqs)
	}
}

func TestFetchPR404(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.prStatus = http.StatusNotFound })
	c := newTestClient(t, f, keyPEM)

	_, err := c.FetchPR(testCtx(), "gigawhat", "repo", 7)
	var a *APIError
	if !errors.As(err, &a) || a.Status != http.StatusNotFound {
		t.Fatalf("err = %v, want APIError 404 (C8 maps it to PR_NOT_OPEN, A-49)", err)
	}
}

func TestListAppReviews(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.reviewsTotal = 3 })
	c := newTestClient(t, f, keyPEM)

	reviews, err := c.ListAppReviews(testCtx(), "gigawhat", "repo", 7)
	if err != nil {
		t.Fatalf("ListAppReviews: %v", err)
	}
	if len(reviews) != 3 {
		t.Fatalf("len = %d, want 3", len(reviews))
	}
	// The A-5 REST identity surface, verbatim.
	for i, rv := range reviews {
		if rv.AuthorLogin != "autopen-fake[bot]" || rv.AuthorType != "Bot" {
			t.Errorf("review %d identity = %q/%q, want autopen-fake[bot]/Bot", i, rv.AuthorLogin, rv.AuthorType)
		}
		if rv.CommitID != "353cbb768b081f963302ca61b0fd359a45a64f37" {
			t.Errorf("review %d CommitID = %q", i, rv.CommitID)
		}
		if rv.ID != int64(1000+i) || rv.Body != "body-"+strconv.Itoa(i) {
			t.Errorf("review %d = %+v, want id 1000+%d body body-%d", i, rv, i, i)
		}
		if rv.CreatedAt.IsZero() {
			t.Errorf("review %d CreatedAt is zero, want the submitted_at", i)
		}
	}
}

// TestListAppReviewsPages: 103 reviews → two pages (100 + 3).
func TestListAppReviewsPages(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.reviewsTotal = 103 })
	c := newTestClient(t, f, keyPEM)

	reviews, err := c.ListAppReviews(testCtx(), "gigawhat", "repo", 7)
	if err != nil {
		t.Fatalf("ListAppReviews: %v", err)
	}
	if len(reviews) != 103 {
		t.Fatalf("len = %d, want 103", len(reviews))
	}
	if got := len(f.requests("/repos/gigawhat/repo/pulls/7/reviews")); got != 2 {
		t.Errorf("list calls = %d, want 2 (100 + 3)", got)
	}
}

// TestListAppReviewsEmpty: zero reviews → an empty result, not an error.
func TestListAppReviewsEmpty(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	c := newTestClient(t, f, keyPEM)

	reviews, err := c.ListAppReviews(testCtx(), "gigawhat", "repo", 7)
	if err != nil {
		t.Fatalf("ListAppReviews: %v", err)
	}
	if len(reviews) != 0 {
		t.Errorf("len = %d, want 0", len(reviews))
	}
}

// TestApprove pins the request body ({event: APPROVE, body, commit_id — the
// step-4 head SHA, A-17}) and the returned review URL.
func TestApprove(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	c := newTestClient(t, f, keyPEM)

	headSHA := "353cbb768b081f963302ca61b0fd359a45a64f37"
	htmlURL, err := c.Approve(testCtx(), "gigawhat", "repo", 7, headSHA, "🚨 break-glass approval via autopen\nRequested by: @alice")
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if htmlURL != "https://github.com/gigawhat/repo/pull/7#pullrequestreview-6302140980" {
		t.Errorf("htmlURL = %q", htmlURL)
	}
	reqs := f.requests("/repos/gigawhat/repo/pulls/7/reviews")
	if len(reqs) != 1 {
		t.Fatalf("create calls = %d, want 1", len(reqs))
	}
	for _, want := range []string{`"event":"APPROVE"`, `"commit_id":"353cbb768b081f963302ca61b0fd359a45a64f37"`, `"body":"`} {
		if !strings.Contains(reqs[0].body, want) {
			t.Errorf("request body missing %q (body: %s)", want, reqs[0].body)
		}
	}
	if !strings.HasPrefix(reqs[0].auth, "ghs_test_") {
		t.Errorf("auth = %q, want the installation token", reqs[0].auth)
	}
}

// TestApproveHeadMoved: a 404/422 from the create surfaces as APIError with
// the real status (C8 maps it to commit_moved, A-17).
func TestApproveHeadMoved(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.approveStatus = http.StatusUnprocessableEntity })
	c := newTestClient(t, f, keyPEM)

	_, err := c.Approve(testCtx(), "gigawhat", "repo", 7, "353cbb768b081f963302ca61b0fd359a45a64f37", "body")
	var a *APIError
	if !errors.As(err, &a) || a.Status != http.StatusUnprocessableEntity {
		t.Fatalf("err = %v, want APIError 422", err)
	}
}

// TestBuildReviewBody asserts the exact A-14 template, including the
// verbatim pinned example from PLAN.md §Review body.
func TestBuildReviewBody(t *testing.T) {
	const want = "🚨 break-glass approval via autopen\n" +
		"Requested by: @alice\n" +
		"Request ID: 3f2a9c1b8e4d0a5f6c7b8e9d0a1b2c3d\n" +
		"Reason:\n" +
		"> Incident INC-123:\n" +
		"> rolling back a bad deploy"
	if got := BuildReviewBody("alice", "Incident INC-123:\nrolling back a bad deploy", "3f2a9c1b8e4d0a5f6c7b8e9d0a1b2c3d"); got != want {
		t.Errorf("BuildReviewBody = %q, want %q (byte-exact)", got, want)
	}
}

func TestBuildReviewBodySingleLine(t *testing.T) {
	got := BuildReviewBody("bob", "one line only", "aa11bb22cc33dd44ee55ff6677889900")
	const want = "🚨 break-glass approval via autopen\nRequested by: @bob\nRequest ID: aa11bb22cc33dd44ee55ff6677889900\nReason:\n> one line only"
	if got != want {
		t.Errorf("BuildReviewBody = %q, want %q", got, want)
	}
}

func TestBuildReviewBodyBlankLine(t *testing.T) {
	got := BuildReviewBody("bob", "line one\n\nline three", "id")
	const want = "🚨 break-glass approval via autopen\nRequested by: @bob\nRequest ID: id\nReason:\n> line one\n> \n> line three"
	if got != want {
		t.Errorf("BuildReviewBody = %q, want %q", got, want)
	}
}

func TestReviewMarkerLine(t *testing.T) {
	const want = "🚨 break-glass approval via autopen"
	if ReviewMarkerLine != want {
		t.Errorf("ReviewMarkerLine = %q, want %q", ReviewMarkerLine, want)
	}
}

// TestApproveGoneInstallation: an installation that vanished between step 3
// and step 9 is a distinct sentinel, never a 404/PR_NOT_OPEN.
func TestApproveGoneInstallation(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.installStatus = http.StatusNotFound })
	c := newTestClient(t, f, keyPEM)

	_, err := c.Approve(testCtx(), "gigawhat", "repo", 7, "353cbb768b081f963302ca61b0fd359a45a64f37", "body")
	if !errors.Is(err, errInstallationGone) {
		t.Fatalf("err = %v, want errInstallationGone", err)
	}
	if _, ok := err.(*APIError); ok {
		t.Error("got *APIError — C8 could mis-map this; want the sentinel")
	}
}
