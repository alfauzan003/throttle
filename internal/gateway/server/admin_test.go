package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

type stubAdminStore struct {
	upsertUserParams []postgres.UpsertUserParams
	upsertUserResp   postgres.User
	upsertUserErr    error

	assignRuleParams []postgres.AssignQuotaRuleParams
	assignRuleErr    error

	createKeyParams []postgres.CreateAPIKeyParams
	createKeyResp   postgres.ApiKey
	createKeyErr    error
}

func (s *stubAdminStore) UpsertUser(ctx context.Context, arg postgres.UpsertUserParams) (postgres.User, error) {
	s.upsertUserParams = append(s.upsertUserParams, arg)
	return s.upsertUserResp, s.upsertUserErr
}

func (s *stubAdminStore) AssignQuotaRule(ctx context.Context, arg postgres.AssignQuotaRuleParams) error {
	s.assignRuleParams = append(s.assignRuleParams, arg)
	return s.assignRuleErr
}

func (s *stubAdminStore) CreateAPIKey(ctx context.Context, arg postgres.CreateAPIKeyParams) (postgres.ApiKey, error) {
	s.createKeyParams = append(s.createKeyParams, arg)
	return s.createKeyResp, s.createKeyErr
}

func TestAdminIssueKeyRejectsMissingToken(t *testing.T) {
	h := NewAdminHandler("super-secret", &stubAdminStore{})
	req := httptest.NewRequest(http.MethodPost, "/api/admin/issue-key", bytes.NewBufferString(`{}`))
	rec := httptest.NewRecorder()

	h.IssueKey(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestAdminIssueKeyRejectsWrongToken(t *testing.T) {
	h := NewAdminHandler("super-secret", &stubAdminStore{})
	req := httptest.NewRequest(http.MethodPost, "/api/admin/issue-key", bytes.NewBufferString(`{}`))
	req.Header.Set("X-Admin-Token", "guess")
	rec := httptest.NewRecorder()

	h.IssueKey(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestAdminIssueKeyRejectsEmptyConfiguredToken(t *testing.T) {
	h := NewAdminHandler("", &stubAdminStore{})
	req := httptest.NewRequest(http.MethodPost, "/api/admin/issue-key", bytes.NewBufferString(`{}`))
	req.Header.Set("X-Admin-Token", "anything")
	rec := httptest.NewRecorder()

	h.IssueKey(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("empty admin token must hard-deny, got %d", rec.Code)
	}
}

func TestAdminIssueKeyRejectsBadEmail(t *testing.T) {
	h := NewAdminHandler("super-secret", &stubAdminStore{})
	body, _ := json.Marshal(map[string]string{"github_login": "demo", "email": "bogus"})
	req := httptest.NewRequest(http.MethodPost, "/api/admin/issue-key", bytes.NewReader(body))
	req.Header.Set("X-Admin-Token", "super-secret")
	rec := httptest.NewRecorder()

	h.IssueKey(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestAdminIssueKeyCreatesSyntheticUserAndKey(t *testing.T) {
	store := &stubAdminStore{
		upsertUserResp: postgres.User{ID: 44, GithubID: -77, GithubLogin: "demo-user"},
		createKeyResp:  postgres.ApiKey{ID: 88, UserID: 44, Name: "demo-laptop"},
	}
	h := NewAdminHandler("super-secret", store)
	body, _ := json.Marshal(map[string]string{
		"github_login": "demo-user",
		"email":        "a@b.test",
		"key_name":     "demo-laptop",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/admin/issue-key", bytes.NewReader(body))
	req.Header.Set("X-Admin-Token", "super-secret")
	rec := httptest.NewRecorder()

	h.IssueKey(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if len(store.upsertUserParams) != 1 || store.upsertUserParams[0].GithubLogin != "demo-user" {
		t.Fatalf("unexpected upsert params: %+v", store.upsertUserParams)
	}
	if store.upsertUserParams[0].GithubID >= 0 {
		t.Fatalf("expected synthetic negative github id, got %d", store.upsertUserParams[0].GithubID)
	}
	if len(store.assignRuleParams) != 3 {
		t.Fatalf("expected 3 default quota assignments, got %+v", store.assignRuleParams)
	}
	if len(store.createKeyParams) != 1 {
		t.Fatalf("expected one key create call, got %+v", store.createKeyParams)
	}
	if store.createKeyParams[0].UserID != 44 || store.createKeyParams[0].Name != "demo-laptop" {
		t.Fatalf("unexpected key create params: %+v", store.createKeyParams[0])
	}
	if store.createKeyParams[0].PrefixHash == "" || store.createKeyParams[0].KeyHash == "" {
		t.Fatalf("expected hashed credentials, got %+v", store.createKeyParams[0])
	}

	var resp issueKeyResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.UserID != 44 || resp.KeyID != 88 || resp.Plain == "" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if got := auth.PrefixHash(resp.Plain); got != store.createKeyParams[0].PrefixHash {
		t.Fatalf("plain key prefix hash mismatch: %s vs %s", got, store.createKeyParams[0].PrefixHash)
	}
	if !auth.VerifyKey(resp.Plain, store.createKeyParams[0].KeyHash) {
		t.Fatalf("response plain key does not match stored hash")
	}
}
