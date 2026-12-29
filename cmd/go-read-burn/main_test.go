package main

import (
	"bytes"
	"embed"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

func TestLoadConfig(t *testing.T) {
	// An empty value is not the same as an unset variable. Save the
	// caller's environment with Setenv before removing each override.
	for _, key := range []string{"GRB_DB_PATH", "GRB_LISTEN_HOST", "GRB_LISTEN_PORT"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name string
		env  map[string]string
		want Config
	}{
		{
			name: "defaults",
			want: Config{DBPath: "db/secrets.db", ListenHost: "0.0.0.0", ListenPort: "80"},
		},
		{
			name: "port override preserves other defaults",
			env:  map[string]string{"GRB_LISTEN_PORT": "8080"},
			want: Config{DBPath: "db/secrets.db", ListenHost: "0.0.0.0", ListenPort: "8080"},
		},
		{
			name: "all overrides",
			env: map[string]string{
				"GRB_DB_PATH":     "custom/test.db",
				"GRB_LISTEN_HOST": "127.0.0.1",
				"GRB_LISTEN_PORT": "9000",
			},
			want: Config{DBPath: "custom/test.db", ListenHost: "127.0.0.1", ListenPort: "9000"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			got, err := loadConfig()
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("loadConfig() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParseTemplates(t *testing.T) {
	pages, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		data map[string]string
		want string
	}{
		{"index.html", nil, `<form`},
		{"link.html", map[string]string{"ShareURL": "https://example.invalid/get/demo"}, `value="https://example.invalid/get/demo"`},
		{"secret.html", map[string]string{"Secret": "sample text"}, "sample text"},
		{"error.html", map[string]string{"Error": "A & B"}, "A &amp; B"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body bytes.Buffer
			if err := pages.ExecuteTemplate(&body, tt.name, tt.data); err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(body.Bytes(), []byte(tt.want)) {
				t.Errorf("rendered page missing %q", tt.want)
			}
		})
	}
}

func TestParseTemplates_MissingViews(t *testing.T) {
	original := views
	t.Cleanup(func() { views = original })
	views = embed.FS{}

	if _, err := parseTemplates(); err == nil {
		t.Error("parseTemplates() succeeded without any embedded views")
	}
}

func TestCreateServer(t *testing.T) {
	router := mux.NewRouter()
	srv := createServer("127.0.0.1", "8080", router)

	if srv.Addr != "127.0.0.1:8080" {
		t.Errorf("Addr = %q, want 127.0.0.1:8080", srv.Addr)
	}
	if srv.Handler != router {
		t.Error("server does not use the supplied router")
	}
	if srv.ReadTimeout != 15*time.Second || srv.WriteTimeout != 15*time.Second {
		t.Errorf("read/write timeouts = %v/%v, want 15s each", srv.ReadTimeout, srv.WriteTimeout)
	}
}

func TestCreateDBDir(t *testing.T) {
	// Create a temporary directory for testing
	tempDir, err := os.MkdirTemp("", "test")
	if err != nil {
		t.Fatalf("Failed to create temp directory: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// Test case: Directory does not exist
	dbPath := tempDir + "/db/secrets.db"
	err = createDBDir(dbPath)
	if err != nil {
		t.Errorf("Failed to create directory: %v", err)
	}

	// Check if directory was created
	_, err = os.Stat(tempDir + "/db")
	if os.IsNotExist(err) {
		t.Errorf("Directory was not created")
	}

	// Test case: Directory already exists
	err = createDBDir(dbPath)
	if err != nil {
		t.Errorf("Failed when directory already exists: %v", err)
	}
}

func TestIndexHandler(t *testing.T) {
	// Initialize templates
	templates = template.Must(template.ParseFS(views, "views/*.html"))

	req, err := http.NewRequest("GET", "/", nil)
	if err != nil {
		t.Fatal(err)
	}

	rr := httptest.NewRecorder()
	handler := http.HandlerFunc(IndexHandler)

	handler.ServeHTTP(rr, req)

	if status := rr.Code; status != http.StatusOK {
		t.Errorf("handler returned wrong status code: got %v want %v",
			status, http.StatusOK)
	}

	// Execute template to get expected HTML content
	var index bytes.Buffer
	if err := templates.ExecuteTemplate(&index, "index.html", nil); err != nil {
		t.Fatal(err)
	}

	expected := index.String()
	if rr.Body.String() != expected {
		t.Errorf("handler returned unexpected body: got %v want %v",
			rr.Body.String(), expected)
	}
}

func TestSecretTemplateXSSProtection(t *testing.T) {
	// Initialize templates
	templates = template.Must(template.ParseFS(views, "views/*.html"))

	tests := []struct {
		name           string
		secret         string
		shouldContain  string
		shouldNotMatch string
	}{
		{
			name:           "script tag XSS payload",
			secret:         "<script>alert(1)</script>",
			shouldContain:  "&lt;script&gt;alert(1)&lt;/script&gt;",
			shouldNotMatch: "<script>alert(1)</script>",
		},
		{
			name:           "img onerror XSS payload",
			secret:         "<img onerror=alert(1)>",
			shouldContain:  "&lt;img onerror=alert(1)&gt;",
			shouldNotMatch: "<img onerror=alert(1)>",
		},
		{
			name:           "event handler XSS payload",
			secret:         "onclick=\"alert('xss')\"",
			shouldContain:  "onclick=&#34;alert(&#39;xss&#39;)&#34;",
			shouldNotMatch: "onclick=\"alert('xss')\"",
		},
		{
			name:           "svg onclick XSS payload",
			secret:         "<svg onload=alert('xss')></svg>",
			shouldContain:  "&lt;svg onload=alert(&#39;xss&#39;)&gt;&lt;/svg&gt;",
			shouldNotMatch: "<svg onload=alert('xss')></svg>",
		},
		{
			name:           "normal secret is preserved",
			secret:         "This is a safe secret message",
			shouldContain:  "This is a safe secret message",
			shouldNotMatch: "____NO_MATCH____",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Render the secret.html template with the XSS payload
			var output bytes.Buffer
			data := map[string]interface{}{
				"Secret": tt.secret,
			}

			if err := templates.ExecuteTemplate(&output, "secret.html", data); err != nil {
				t.Fatalf("Failed to execute template: %v", err)
			}

			result := output.String()

			// Verify that HTML entities are present (escaped)
			if !bytes.Contains(output.Bytes(), []byte(tt.shouldContain)) {
				t.Errorf("Expected escaped content %q not found in output", tt.shouldContain)
				t.Logf("Output snippet: %s", result[0:min(len(result), 500)])
			}

			// Verify that raw XSS payload is NOT present in the output
			if bytes.Contains(output.Bytes(), []byte(tt.shouldNotMatch)) {
				t.Errorf("Raw XSS payload %q should not be present in output", tt.shouldNotMatch)
				t.Logf("Output snippet: %s", result[0:min(len(result), 500)])
			}
		})
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
