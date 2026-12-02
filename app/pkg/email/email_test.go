package email

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flosch/pongo2/v6"
	"github.com/google/uuid"
)

func TestRenderTemplate_MissingFileReturnsError(t *testing.T) {
	content, err := renderTemplate("html/does_not_exist.html", pongo2.Context{})
	if err == nil {
		t.Fatal("expected an error for missing template file, got nil")
	}
	if content != "" {
		t.Fatalf("expected empty content on error, got %q", content)
	}
}

func TestRenderTemplate_InvalidTemplateReturnsError(t *testing.T) {
	tmpDir := t.TempDir()
	tplPath := filepath.Join(tmpDir, "invalid.html")
	if err := os.WriteFile(tplPath, []byte("{% if unclosed"), 0600); err != nil {
		t.Fatalf("failed to write temp template: %v", err)
	}

	content, err := renderTemplate(tplPath, pongo2.Context{})
	if err == nil {
		t.Fatal("expected an error for invalid template, got nil")
	}
	if content != "" {
		t.Fatalf("expected empty content on error, got %q", content)
	}
}

func TestEmailContentGetters_MissingTemplateDoesNotExit(t *testing.T) {
	// Point working directory to an empty temp directory so relative "html/*.html" paths fail.
	t.Chdir(t.TempDir())

	storeID := uuid.New()

	cases := []struct {
		name string
		fn   func() (string, error)
	}{
		{"welcome", func() (string, error) { return GetWelcomeEmailContent("Alice", "alice@example.com") }},
		{"payment_link", func() (string, error) { return GetNewPaymentLinkEmailContent("mensuel", "https://example.com/pay") }},
		{"license_active", func() (string, error) { return GetNewLicenseActiveEmailContent("https://example.com/lic") }},
		{"reset_password", func() (string, error) { return GetResetPasswordEmailContent("https://example.com/reset") }},
		{"profile_created", func() (string, error) { return GetNewProfileCreatedEmailContent(storeID, "Bob", "1234") }},
		{"store_created", func() (string, error) { return GetNewStoreCreatedEmailContent("Ma Boutique", storeID) }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			content, err := tc.fn()
			if err == nil {
				t.Fatalf("expected error when template is missing, got nil")
			}
			if content != "" {
				t.Fatalf("expected empty content on error, got %q", content)
			}
		})
	}
}

func TestEmailContentGetters_ValidTemplates(t *testing.T) {
	// pkg/email sits at app/pkg/email, so ../.. is app/ where html/ resides.
	t.Chdir(filepath.Join("..", ".."))
	t.Setenv("APP_URL", "https://tili.example.com")

	storeID := uuid.New()

	cases := []struct {
		name     string
		fn       func() (string, error)
		contains string
	}{
		{"welcome", func() (string, error) { return GetWelcomeEmailContent("Alice", "alice@example.com") }, "Alice"},
		{"payment_link", func() (string, error) { return GetNewPaymentLinkEmailContent("mensuel", "https://pay.example.com") }, "https://pay.example.com"},
		{"license_active", func() (string, error) { return GetNewLicenseActiveEmailContent("https://lic.example.com") }, "https://lic.example.com"},
		{"reset_password", func() (string, error) { return GetResetPasswordEmailContent("https://reset.example.com") }, "https://reset.example.com"},
		{"profile_created", func() (string, error) { return GetNewProfileCreatedEmailContent(storeID, "Bob", "1234") }, "Bob"},
		{"store_created", func() (string, error) { return GetNewStoreCreatedEmailContent("Ma Boutique", storeID) }, "Ma Boutique"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			content, err := tc.fn()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !strings.Contains(content, tc.contains) {
				t.Fatalf("expected rendered email to contain %q", tc.contains)
			}
		})
	}
}
