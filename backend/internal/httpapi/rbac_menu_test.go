package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsAllowedMenuType(t *testing.T) {
	allowed := []string{"directory", "page", "button"}
	for _, typ := range allowed {
		if !isAllowedMenuType(typ) {
			t.Fatalf("expected menu type %q to remain allowed for admin UI menus", typ)
		}
	}
	for _, typ := range []string{"", "external", "link", "BUTTON", "btn"} {
		if isAllowedMenuType(typ) {
			t.Fatalf("unexpected menu type allowed: %q", typ)
		}
	}
}

func TestIsValidMenuRoutePath(t *testing.T) {
	for _, path := range []string{"/", "/system/users", "http://example.com", "https://example.com/docs"} {
		if !isValidMenuRoutePath(path) {
			t.Fatalf("expected %q to be valid", path)
		}
	}
	for _, path := range []string{"", "system/users", "ftp://example.com", "example.com"} {
		if isValidMenuRoutePath(path) {
			t.Fatalf("expected %q to be invalid", path)
		}
	}
}

func TestValidateMenuDerivesCodeFromRoutePath(t *testing.T) {
	req := saveMenuRequest{
		Type: "page", Name: "Config", RoutePath: "/system/config", Enabled: true,
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/system/menus", nil)
	if !validateMenu(w, r, req) {
		t.Fatal("expected page without explicit code to pass")
	}
	got := menuInput(req)
	if got.Code != "system_config" {
		t.Fatalf("code = %q, want system_config", got.Code)
	}
}

func TestValidateMenuRoutePath(t *testing.T) {
	validDirectory := saveMenuRequest{
		Type: "directory", Name: "Org", RoutePath: "/organization", Enabled: true,
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/system/menus", nil)
	if !validateMenu(w, r, validDirectory) {
		t.Fatal("expected directory with route path to pass")
	}

	missingRoute := saveMenuRequest{Type: "page", Name: "Users", Enabled: true}
	w = httptest.NewRecorder()
	if validateMenu(w, r, missingRoute) {
		t.Fatal("expected missing route path to fail")
	}
	assertMenuError(t, w, "errors.menu_route_path_required")

	invalidRoute := saveMenuRequest{
		Type: "page", Name: "Users", RoutePath: "organization/users", Enabled: true,
	}
	w = httptest.NewRecorder()
	if validateMenu(w, r, invalidRoute) {
		t.Fatal("expected invalid route prefix to fail")
	}
	assertMenuError(t, w, "errors.menu_route_path_invalid")

	validButton := saveMenuRequest{
		Type: "button", Name: "Create", Code: "system:user:create", Enabled: true,
	}
	w = httptest.NewRecorder()
	if !validateMenu(w, r, validButton) {
		t.Fatal("expected button without route path to pass")
	}
}

func assertMenuError(t *testing.T, w *httptest.ResponseRecorder, message string) {
	t.Helper()
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	var body envelope
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Message != message {
		t.Fatalf("message = %q, want %q", body.Message, message)
	}
}
