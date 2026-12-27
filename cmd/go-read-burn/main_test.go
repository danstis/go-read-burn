package main

import (
	"bytes"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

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

func TestCreateHandler_InputValidation(t *testing.T) {
	form := func(text string) string {
		return "inputText=" + url.QueryEscape(text)
	}
	tests := []struct {
		name string
		body string
		want int
	}{
		{"4000 characters", form(strings.Repeat("a", 4000)), http.StatusOK},
		{"4001 characters", form(strings.Repeat("a", 4001)), http.StatusBadRequest},
		{"multibyte characters", form(strings.Repeat("界", 4000)), http.StatusOK},
		{"emoji at limit", form(strings.Repeat("😀", 2000)), http.StatusOK},
		{"emoji over limit", form(strings.Repeat("😀", 2000) + "a"), http.StatusBadRequest},
		{"CRLF at limit", form(strings.Repeat("a", 3999) + "\r\n"), http.StatusOK},
		{"CRLF over limit", form(strings.Repeat("a", 4000) + "\r\n"), http.StatusBadRequest},
		{"malformed form", "inputText=%ZZ", http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/create", strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rr := httptest.NewRecorder()

			CreateHandler(rr, req)

			if rr.Code != tt.want {
				t.Errorf("status = %d, want %d", rr.Code, tt.want)
			}
		})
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
