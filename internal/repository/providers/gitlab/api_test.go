package gitlab

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	configv1alpha1 "github.com/padok-team/burrito/api/v1alpha1"
	"github.com/padok-team/burrito/internal/annotations"
	"github.com/padok-team/burrito/internal/repository/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gitlab "gitlab.com/gitlab-org/api/client-go/v3"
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
	client, err := gitlab.NewClient("test-token", gitlab.WithBaseURL(server.URL), gitlab.WithoutRetries())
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
				Url: "https://gitlab.com/owner/repo",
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

func TestAPIProvider_Comment_CreatesNewNoteWhenNoneManaged(t *testing.T) {
	created := false
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests/42/notes", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			fmt.Fprint(w, "[]")
		case http.MethodPost:
			created = true
			fmt.Fprint(w, "{}")
		default:
			t.Fatalf("unexpected method %s", r.Method)
		}
	})

	api := newTestAPIProvider(t, mux)
	err := api.Comment(testRepository(), testPullRequest("42"), &fakeComment{body: "hello"})
	require.NoError(t, err)
	assert.True(t, created, "expected a new note to be created")
}

func TestAPIProvider_Comment_EditsExistingManagedNote(t *testing.T) {
	edited := false
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/user", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		fmt.Fprint(w, `{"id": 5, "username": "burrito-bot"}`)
	})
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests/42/notes", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		fmt.Fprint(w, `[{"id": 7, "body": "previous body\n\n<!-- burrito:pull-request-comment -->", "author": {"id": 5, "username": "burrito-bot"}}]`)
	})
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests/42/notes/7", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPut, r.Method)
		edited = true
		fmt.Fprint(w, "{}")
	})

	api := newTestAPIProvider(t, mux)
	err := api.Comment(testRepository(), testPullRequest("42"), &fakeComment{body: "hello"})
	require.NoError(t, err)
	assert.True(t, edited, "expected the managed note to be edited instead of duplicated")
}

func TestAPIProvider_Comment_FindsManagedNoteAcrossPages(t *testing.T) {
	edited := false
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/user", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		fmt.Fprint(w, `{"id": 5, "username": "burrito-bot"}`)
	})
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests/42/notes", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			fmt.Fprint(w, `[{"id": 7, "body": "previous body\n\n<!-- burrito:pull-request-comment -->", "author": {"id": 5, "username": "burrito-bot"}}]`)
			return
		}
		w.Header().Set("X-Next-Page", "2")
		w.Header().Set("X-Total-Pages", "2")
		fmt.Fprint(w, `[{"id": 1, "body": "unrelated note"}]`)
	})
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests/42/notes/7", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPut, r.Method)
		edited = true
		fmt.Fprint(w, "{}")
	})

	api := newTestAPIProvider(t, mux)
	err := api.Comment(testRepository(), testPullRequest("42"), &fakeComment{body: "hello"})
	require.NoError(t, err)
	assert.True(t, edited, "expected the managed note on the second page to be found and edited")
}

func TestAPIProvider_Comment_CreatesOwnNoteWhenManagedNoteBelongsToAnotherUser(t *testing.T) {
	created := false
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/user", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		fmt.Fprint(w, `{"id": 5, "username": "burrito-bot"}`)
	})
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests/42/notes", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			fmt.Fprint(w, `[{"id": 7, "body": "other instance body\n\n<!-- burrito:pull-request-comment -->", "author": {"id": 9, "username": "other-burrito"}}]`)
		case http.MethodPost:
			created = true
			fmt.Fprint(w, "{}")
		default:
			t.Fatalf("unexpected method %s", r.Method)
		}
	})
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests/42/notes/7", func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("must not edit a note written by another user, got %s", r.Method)
	})

	api := newTestAPIProvider(t, mux)
	err := api.Comment(testRepository(), testPullRequest("42"), &fakeComment{body: "hello"})
	require.NoError(t, err)
	assert.True(t, created, "expected a new note to be created for the current user")
}

func TestAPIProvider_Comment_SkipsOtherUsersManagedNoteAndEditsOwn(t *testing.T) {
	editedOwn := false
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/user", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		fmt.Fprint(w, `{"id": 5, "username": "burrito-bot"}`)
	})
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests/42/notes", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		fmt.Fprint(w, `[{"id": 7, "body": "other instance body\n\n<!-- burrito:pull-request-comment -->", "author": {"id": 9, "username": "other-burrito"}}, {"id": 8, "body": "previous body\n\n<!-- burrito:pull-request-comment -->", "author": {"id": 5, "username": "burrito-bot"}}]`)
	})
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests/42/notes/7", func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("must not edit a note written by another user, got %s", r.Method)
	})
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests/42/notes/8", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPut, r.Method)
		editedOwn = true
		fmt.Fprint(w, "{}")
	})

	api := newTestAPIProvider(t, mux)
	err := api.Comment(testRepository(), testPullRequest("42"), &fakeComment{body: "hello"})
	require.NoError(t, err)
	assert.True(t, editedOwn, "expected the current user's managed note to be edited")
}

func TestAPIProvider_Comment_ReturnsErrorWhenCurrentUserLookupFails(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/user", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests/42/notes", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		fmt.Fprint(w, `[{"id": 7, "body": "previous body\n\n<!-- burrito:pull-request-comment -->", "author": {"id": 5, "username": "burrito-bot"}}]`)
	})

	api := newTestAPIProvider(t, mux)
	err := api.Comment(testRepository(), testPullRequest("42"), &fakeComment{body: "hello"})
	require.Error(t, err)
}

func TestAPIProvider_ListPullRequests_ReturnsMappedMergeRequests(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		fmt.Fprint(w, `[{"iid": 7, "source_branch": "feature", "target_branch": "main", "sha": "abc123"}]`)
	})

	api := newTestAPIProvider(t, mux)
	pullRequests, err := api.ListPullRequests(testRepository())
	require.NoError(t, err)
	require.Len(t, pullRequests, 1)

	pr := pullRequests[0]
	assert.Equal(t, "repo-7", pr.Name)
	assert.Equal(t, "feature", pr.Spec.Branch)
	assert.Equal(t, "main", pr.Spec.Base)
	assert.Equal(t, "7", pr.Spec.ID)
	assert.Equal(t, "abc123", pr.Annotations[annotations.LastBranchCommit])
}

func TestAPIProvider_ListPullRequests_FollowsPagination(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			fmt.Fprint(w, `[{"iid": 2, "source_branch": "b", "target_branch": "main", "sha": "sha2"}]`)
			return
		}
		w.Header().Set("X-Next-Page", "2")
		w.Header().Set("X-Total-Pages", "2")
		fmt.Fprint(w, `[{"iid": 1, "source_branch": "a", "target_branch": "main", "sha": "sha1"}]`)
	})

	api := newTestAPIProvider(t, mux)
	pullRequests, err := api.ListPullRequests(testRepository())
	require.NoError(t, err)
	require.Len(t, pullRequests, 2)
}

func TestAPIProvider_ListPullRequests_ReturnsErrorWhenListFails(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	api := newTestAPIProvider(t, mux)
	_, err := api.ListPullRequests(testRepository())
	require.Error(t, err)
}

func TestAPIProvider_Comment_ReturnsErrorWhenListingNotesFails(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests/42/notes", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	api := newTestAPIProvider(t, mux)
	err := api.Comment(testRepository(), testPullRequest("42"), &fakeComment{body: "hello"})
	require.Error(t, err)
}

func TestAPIProvider_SetStatus_PostsRunningState(t *testing.T) {
	var gotState string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/statuses/sha123", func(w http.ResponseWriter, r *http.Request) {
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
	assert.Equal(t, "running", gotState)
}

// Commit statuses posted for a commit pushed directly to the base branch have no merge
// request to attach to, so SetStatus is called with a nil one.
func TestAPIProvider_SetStatus_AcceptsANilPullRequest(t *testing.T) {
	called := false
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/statuses/sha123", func(w http.ResponseWriter, r *http.Request) {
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

func TestToGitlabBuildState(t *testing.T) {
	assert.Equal(t, gitlab.Running, toGitlabBuildState(types.StateRunning))
	assert.Equal(t, gitlab.Pending, toGitlabBuildState(types.StatePending))
	assert.Equal(t, gitlab.Success, toGitlabBuildState(types.StateSuccess))
	assert.Equal(t, gitlab.Failed, toGitlabBuildState(types.StateFailure))
}

func TestAPIProvider_GetPullRequestTitle_ReturnsTitle(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests/42", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		fmt.Fprint(w, `{"iid": 42, "title": "Add a bucket"}`)
	})

	api := newTestAPIProvider(t, mux)
	title, err := api.GetPullRequestTitle(testRepository(), testPullRequest("42"))
	require.NoError(t, err)
	assert.Equal(t, "Add a bucket", title)
}

func TestAPIProvider_GetPullRequestTitle_ReturnsErrorWhenGetFails(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/projects/owner%2Frepo/merge_requests/42", func(w http.ResponseWriter, r *http.Request) {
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
