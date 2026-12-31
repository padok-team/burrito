package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/labstack/echo/v5"
)

func TestHandleUserInfo(t *testing.T) {
	tests := []struct {
		name       string
		context    map[string]any
		wantStatus int
		want       map[string]string
	}{
		{
			name: "OIDC session",
			context: map[string]any{
				"user_id":      "1234",
				"user_email":   "user@example.com",
				"user_name":    "Some User",
				"user_picture": "https://example.com/user.png",
			},
			wantStatus: http.StatusOK,
			want: map[string]string{
				"id":      "1234",
				"email":   "user@example.com",
				"name":    "Some User",
				"picture": "https://example.com/user.png",
			},
		},
		{
			name: "basic auth session has no picture",
			context: map[string]any{
				"user_id":    "admin",
				"user_email": "admin@burrito.tf",
				"user_name":  "admin",
			},
			wantStatus: http.StatusOK,
			want: map[string]string{
				"id":      "admin",
				"email":   "admin@burrito.tf",
				"name":    "admin",
				"picture": "",
			},
		},
		{
			name:       "not authenticated",
			context:    map[string]any{},
			wantStatus: http.StatusUnauthorized,
			want:       map[string]string{"error": "User not authenticated"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c := echo.New().NewContext(httptest.NewRequest(http.MethodGet, "/auth/user", nil), rec)
			for k, v := range tt.context {
				c.Set(k, v)
			}

			if err := HandleUserInfo(c); err != nil {
				t.Fatalf("HandleUserInfo() returned an error: %v", err)
			}

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			got := map[string]string{}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("could not decode body %q: %v", rec.Body.String(), err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("body = %v, want %v", got, tt.want)
			}
		})
	}
}
