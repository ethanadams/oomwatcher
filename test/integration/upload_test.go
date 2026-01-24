package integration

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const dumpserverURL = "http://localhost:8888"

// TestUploadFlow tests the complete dump upload flow
func TestUploadFlow(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	// Wait for dumpserver to be ready
	waitForDumpserver(t)

	t.Run("legacy upload format", func(t *testing.T) {
		// Create mock heap dump
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		_, err := gz.Write([]byte("mock heap dump data"))
		require.NoError(t, err)
		err = gz.Close()
		require.NoError(t, err)

		filename := fmt.Sprintf("heap-default-testpod-%s-85pct.pb.gz", time.Now().Format("20060102-150405"))

		// Upload
		resp, err := http.Post(
			fmt.Sprintf("%s/api/upload?filename=%s", dumpserverURL, filename),
			"application/octet-stream",
			&buf,
		)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusCreated, resp.StatusCode)

		// Verify response
		var result map[string]interface{}
		err = json.NewDecoder(resp.Body).Decode(&result)
		require.NoError(t, err)
		assert.NotEmpty(t, result["id"])
		assert.Equal(t, filename, result["filename"])
	})

	t.Run("multipart upload with metadata", func(t *testing.T) {
		// Create mock heap dump
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		_, err := gz.Write([]byte("mock heap dump with metadata"))
		require.NoError(t, err)
		err = gz.Close()
		require.NoError(t, err)

		// Create multipart form
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)

		// Add metadata
		metadata := map[string]interface{}{
			"namespace":      "production",
			"pod_name":       "api-server-abc123",
			"deployment_name": "api-server",
			"container_name": "app",
			"memory_percent": 92.5,
			"rapid_growth":   true,
			"growth_rate":    7.2,
		}
		metadataJSON, err := json.Marshal(metadata)
		require.NoError(t, err)
		err = writer.WriteField("metadata", string(metadataJSON))
		require.NoError(t, err)

		// Add file
		part, err := writer.CreateFormFile("file", "heap.pb.gz")
		require.NoError(t, err)
		_, err = io.Copy(part, &buf)
		require.NoError(t, err)
		err = writer.Close()
		require.NoError(t, err)

		// Upload
		resp, err := http.Post(
			fmt.Sprintf("%s/api/upload", dumpserverURL),
			writer.FormDataContentType(),
			&body,
		)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusCreated, resp.StatusCode)

		// Verify response
		var result map[string]interface{}
		err = json.NewDecoder(resp.Body).Decode(&result)
		require.NoError(t, err)
		assert.NotEmpty(t, result["id"])

		// Verify dump was stored
		time.Sleep(100 * time.Millisecond)
		listResp, err := http.Get(fmt.Sprintf("%s/api/files", dumpserverURL))
		require.NoError(t, err)
		defer listResp.Body.Close()

		var dumps []map[string]interface{}
		err = json.NewDecoder(listResp.Body).Decode(&dumps)
		require.NoError(t, err)
		assert.NotEmpty(t, dumps)

		// Find our dump
		var found bool
		for _, dump := range dumps {
			if dump["id"] == result["id"] {
				found = true
				assert.Equal(t, "production", dump["namespace"])
				assert.Equal(t, "api-server-abc123", dump["pod_name"])
				assert.Equal(t, 92.5, dump["memory_percent"])
				assert.Equal(t, true, dump["rapid_growth"])
				assert.Equal(t, 7.2, dump["growth_rate"])
				break
			}
		}
		assert.True(t, found, "uploaded dump not found in list")
	})
}

func waitForDumpserver(t *testing.T) {
	timeout := time.After(30 * time.Second)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-timeout:
			t.Fatal("timeout waiting for dumpserver")
		case <-ticker.C:
			resp, err := http.Get(fmt.Sprintf("%s/health", dumpserverURL))
			if err == nil && resp.StatusCode == http.StatusOK {
				resp.Body.Close()
				return
			}
			if resp != nil {
				resp.Body.Close()
			}
		}
	}
}
