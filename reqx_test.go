package reqx

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClient_Get(t *testing.T) {
	// 1. Create a mock server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify the request method, headers, and params
		if r.Method != http.MethodGet {
			t.Errorf("Expected GET, got %s", r.Method)
		}
		if r.Header.Get("X-Test") != "true" {
			t.Errorf("Expected Header X-Test=true")
		}
		if r.URL.Query().Get("search") != "golang" {
			t.Errorf("Expected Query Param search=golang")
		}

		// Send a mock JSON response
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"message": "success", "id": 1}`))
	}))
	defer server.Close()

	// 2. Test your reqx Client
	client := New()
	res, err := client.Get(server.URL).
		Header("X-Test", "true").
		Param("search", "golang").
		Do(context.Background())

	if err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}

	if res.StatusCode != 200 {
		t.Errorf("Expected status 200, got %d", res.StatusCode)
	}

	// 3. Test the JSON Decode method
	var data map[string]any
	err = res.Decode(&data)
	if err != nil {
		t.Fatalf("Failed to decode JSON: %v", err)
	}

	if data["message"] != "success" {
		t.Errorf("Expected message 'success', got %v", data["message"])
	}
}

func TestClient_PostJSON(t *testing.T) {
	// 1. Create a mock server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("Expected POST, got %s", r.Method)
		}

		body, _ := io.ReadAll(r.Body)
		defer r.Body.Close()

		var reqData map[string]string
		json.Unmarshal(body, &reqData)

		if reqData["name"] != "reqx" {
			t.Errorf("Expected JSON body to contain name=reqx")
		}

		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	// 2. Test your reqx Client
	client := New()
	res, err := client.Post(server.URL).
		JSON(map[string]string{"name": "reqx"}).
		Do(context.Background())

	if err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}

	if res.StatusCode != 201 {
		t.Errorf("Expected status 201 Created, got %d", res.StatusCode)
	}
}

func TestClient_HTTPError(t *testing.T) {
	// 1. Create a mock server returning a 400 Bad Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte("invalid input"))
	}))
	defer server.Close()

	client := New()
	res, err := client.Get(server.URL).Do(context.Background())

	// 2. Assert that Do() returns an error for 400+ status codes
	if err == nil {
		t.Fatalf("Expected an error for HTTP 400, got nil")
	}

	// 3. Assert it's our custom HTTPError type
	httpErr, ok := err.(*HTTPError)
	if !ok {
		t.Fatalf("Expected error to be of type *HTTPError, got %T", err)
	}

	if httpErr.StatusCode != 400 {
		t.Errorf("Expected HTTPError.StatusCode to be 400, got %d", httpErr.StatusCode)
	}

	if res != nil {
		t.Errorf("Expected response to be nil on error, got %v", res)
	}
}
