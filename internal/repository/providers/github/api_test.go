package github

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/go-github/v92/github"
	configv1alpha1 "github.com/padok-team/burrito/api/v1alpha1"
	"github.com/padok-team/burrito/internal/annotations"
	"github.com/padok-team/burrito/internal/repository/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type fakeComment struct {
	body string
}

func (c *fakeComment) Generate(commit string) (string, error) {
	return c.body, nil
}

func newTestAPIProvider(t *testing.T, mux *http.ServeMux) *APIProvider {
	t.Helper()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	baseURL := server.URL + "/"
	client, err := github.NewClient(github.WithURLs(&baseURL, &baseURL))
	require.NoError(t, err)
	return &APIProvider{client: client}
}

func testRepository() *configv1alpha1.TerraformRepository {
	return &configv1alpha1.TerraformRepository{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "repo",
			Namespace: "default",
		},
		Spec: configv1alpha1.TerraformRepositorySpec{
			Repository: configv1alpha1.TerraformRepositoryRepository{
				Url: "https://github.com/owner/repo",
			},
		},
	}
}

func testPullRequest(id string) *configv1alpha1.TerraformPullRequest {
	return &configv1alpha1.TerraformPullRequest{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "pr",
			Namespace: "default",
		},
		Spec: configv1alpha1.TerraformPullRequestSpec{
			ID: id,
		},
	}
}

func TestAPIProvider_Comment_CreatesNewCommentWhenNoneManaged(t *testing.T) {
	created := false
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/owner/repo/issues/42/comments", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode([]*github.IssueComment{})
		case http.MethodPost:
			created = true
			_ = json.NewEncoder(w).Encode(&github.IssueComment{})
		default:
			t.Fatalf("unexpected method %s", r.Method)
		}
	})

	api := newTestAPIProvider(t, mux)
	err := api.Comment(testRepository(), testPullRequest("42"), &fakeComment{body: "hello"})
	require.NoError(t, err)
	assert.True(t, created, "expected a new comment to be created")
}

func TestAPIProvider_Comment_EditsExistingManagedComment(t *testing.T) {
	edited := false
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/owner/repo/issues/42/comments", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		_ = json.NewEncoder(w).Encode([]*github.IssueComment{
			{
				ID:   github.Ptr(int64(7)),
				Body: github.Ptr("previous body\n\n<!-- burrito:pull-request-comment -->"),
			},
		})
	})
	mux.HandleFunc("/repos/owner/repo/issues/comments/7", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPatch, r.Method)
		edited = true
		_ = json.NewEncoder(w).Encode(&github.IssueComment{})
	})

	api := newTestAPIProvider(t, mux)
	err := api.Comment(testRepository(), testPullRequest("42"), &fakeComment{body: "hello"})
	require.NoError(t, err)
	assert.True(t, edited, "expected the managed comment to be edited instead of duplicated")
}

func TestAPIProvider_Comment_FindsManagedCommentAcrossPages(t *testing.T) {
	edited := false
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/owner/repo/issues/42/comments", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			_ = json.NewEncoder(w).Encode([]*github.IssueComment{
				{ID: github.Ptr(int64(7)), Body: github.Ptr("previous body\n\n<!-- burrito:pull-request-comment -->")},
			})
			return
		}
		w.Header().Set("Link", `<https://example.com?page=2>; rel="next"`)
		_ = json.NewEncoder(w).Encode([]*github.IssueComment{{ID: github.Ptr(int64(1)), Body: github.Ptr("unrelated comment")}})
	})
	mux.HandleFunc("/repos/owner/repo/issues/comments/7", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPatch, r.Method)
		edited = true
		_ = json.NewEncoder(w).Encode(&github.IssueComment{})
	})

	api := newTestAPIProvider(t, mux)
	err := api.Comment(testRepository(), testPullRequest("42"), &fakeComment{body: "hello"})
	require.NoError(t, err)
	assert.True(t, edited, "expected the managed comment on the second page to be found and edited")
}

func TestAPIProvider_ListPullRequests_ReturnsMappedPullRequests(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/owner/repo/pulls", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		_ = json.NewEncoder(w).Encode([]*github.PullRequest{
			{
				Number: github.Ptr(7),
				Head: &github.PullRequestBranch{
					Ref: github.Ptr("feature"),
					SHA: github.Ptr("abc123"),
				},
				Base: &github.PullRequestBranch{
					Ref: github.Ptr("main"),
				},
			},
			nil,
		})
	})

	api := newTestAPIProvider(t, mux)
	pullRequests, err := api.ListPullRequests(testRepository())
	require.NoError(t, err)
	require.Len(t, pullRequests, 1)

	pr := pullRequests[0]
	assert.Equal(t, fmt.Sprintf("%s-%d", "repo", 7), pr.Name)
	assert.Equal(t, "feature", pr.Spec.Branch)
	assert.Equal(t, "main", pr.Spec.Base)
	assert.Equal(t, "7", pr.Spec.ID)
	assert.Equal(t, "abc123", pr.Annotations[annotations.LastBranchCommit])
}

func TestAPIProvider_ListPullRequests_FollowsPagination(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/owner/repo/pulls", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			_ = json.NewEncoder(w).Encode([]*github.PullRequest{{Number: github.Ptr(2), Head: &github.PullRequestBranch{Ref: github.Ptr("b"), SHA: github.Ptr("sha2")}, Base: &github.PullRequestBranch{Ref: github.Ptr("main")}}})
			return
		}
		w.Header().Set("Link", `<https://example.com?page=2>; rel="next"`)
		_ = json.NewEncoder(w).Encode([]*github.PullRequest{{Number: github.Ptr(1), Head: &github.PullRequestBranch{Ref: github.Ptr("a"), SHA: github.Ptr("sha1")}, Base: &github.PullRequestBranch{Ref: github.Ptr("main")}}})
	})

	api := newTestAPIProvider(t, mux)
	pullRequests, err := api.ListPullRequests(testRepository())
	require.NoError(t, err)
	require.Len(t, pullRequests, 2)
}

func TestAPIProvider_ListPullRequests_ReturnsErrorWhenListFails(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/owner/repo/pulls", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	api := newTestAPIProvider(t, mux)
	_, err := api.ListPullRequests(testRepository())
	require.Error(t, err)
}

func TestAPIProvider_Comment_ReturnsErrorWhenListingCommentsFails(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/owner/repo/issues/42/comments", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	api := newTestAPIProvider(t, mux)
	err := api.Comment(testRepository(), testPullRequest("42"), &fakeComment{body: "hello"})
	require.Error(t, err)
}

func TestAPIProvider_SetStatus_MapsRunningToPending(t *testing.T) {
	var gotState string
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/owner/repo/statuses/sha123", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			State string `json:"state"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		gotState = body.State
		fmt.Fprint(w, `{}`)
	})

	api := newTestAPIProvider(t, mux)
	err := api.SetStatus(testRepository(), testPullRequest("42"), types.CommitStatus{
		Phase:  types.PhasePlan,
		State:  types.StateRunning,
		Commit: "sha123",
	})
	require.NoError(t, err)
	assert.Equal(t, "pending", gotState)
}

// Commit statuses posted for a commit pushed directly to the base branch have no pull
// request to attach to, so SetStatus is called with a nil one.
func TestAPIProvider_SetStatus_AcceptsANilPullRequest(t *testing.T) {
	called := false
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/owner/repo/statuses/sha123", func(w http.ResponseWriter, r *http.Request) {
		called = true
		fmt.Fprint(w, `{}`)
	})

	api := newTestAPIProvider(t, mux)
	require.NotPanics(t, func() {
		require.NoError(t, api.SetStatus(testRepository(), nil, types.CommitStatus{
			Phase:  types.PhasePlan,
			State:  types.StateSuccess,
			Commit: "sha123",
		}))
	})
	assert.True(t, called, "expected the status to be posted on the given commit")
}

func TestAPIProvider_SetStatus_DoesNotPanicWithoutAPullRequestNorACommit(t *testing.T) {
	api := newTestAPIProvider(t, http.NewServeMux())
	require.NotPanics(t, func() {
		_ = api.SetStatus(testRepository(), nil, types.CommitStatus{Phase: types.PhasePlan, State: types.StateSuccess})
	})
}

func TestToGithubState(t *testing.T) {
	assert.Equal(t, "pending", toGithubState(types.StateRunning))
	assert.Equal(t, "pending", toGithubState(types.StatePending))
	assert.Equal(t, "success", toGithubState(types.StateSuccess))
	assert.Equal(t, "failure", toGithubState(types.StateFailure))
}

func TestAPIProvider_GetPullRequestTitle_ReturnsTitle(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/owner/repo/pulls/42", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		_ = json.NewEncoder(w).Encode(&github.PullRequest{Number: github.Ptr(42), Title: github.Ptr("Add a bucket")})
	})

	api := newTestAPIProvider(t, mux)
	title, err := api.GetPullRequestTitle(testRepository(), testPullRequest("42"))
	require.NoError(t, err)
	assert.Equal(t, "Add a bucket", title)
}

func TestAPIProvider_GetPullRequestTitle_ReturnsErrorWhenGetFails(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/owner/repo/pulls/42", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})

	api := newTestAPIProvider(t, mux)
	_, err := api.GetPullRequestTitle(testRepository(), testPullRequest("42"))
	require.Error(t, err)
}

func TestAPIProvider_GetPullRequestTitle_ReturnsErrorOnInvalidID(t *testing.T) {
	api := newTestAPIProvider(t, http.NewServeMux())
	_, err := api.GetPullRequestTitle(testRepository(), testPullRequest("not-a-number"))
	require.Error(t, err)
}

func TestAPIProvider_GetChanges_IncludesPreviousPathOfRenamedFiles(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/owner/repo/pulls/42/files", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		_ = json.NewEncoder(w).Encode([]*github.CommitFile{
			{Filename: github.Ptr("envs/staging/main.tf"), Status: github.Ptr("modified")},
			{
				Filename:         github.Ptr("envs/staging/database.tf"),
				PreviousFilename: github.Ptr("envs/prod/database.tf"),
				Status:           github.Ptr("renamed"),
			},
		})
	})

	api := newTestAPIProvider(t, mux)
	changes, err := api.GetChanges(testRepository(), testPullRequest("42"))
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{
		"envs/staging/main.tf",
		"envs/staging/database.tf",
		"envs/prod/database.tf",
	}, changes)
}
