package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const sampleDocument = "This is a performance test document. " +
	"The quick brown fox jumps over the lazy dog. " +
	"Artificial Intelligence is transforming software development. " +
	"Companies are investing heavily in AI agents and automation."

type UploadResponse struct {
	DocumentID string `json:"document_id"`
}

type StatusResponse struct {
	Status string `json:"status"`
}

type TestResult struct {
	RequestID      int
	UploadLatency  time.Duration
	ProcessingTime time.Duration
	Success        bool
	Error          string
}

type loadTestConfig struct {
	baseURL           string
	concurrency       int
	totalRequests     int
	pollInterval      time.Duration
	processingTimeout time.Duration
	client            *http.Client
}

func main() {
	os.Exit(run())
}

func run() int {
	serverURL := flag.String("url", "http://localhost:8080", "Base URL of the document analyzer server")
	concurrency := flag.Int("concurrency", 10, "Number of simultaneous upload workers")
	totalRequests := flag.Int("requests", 20, "Total number of documents to upload")
	filePath := flag.String("file", "", "Path to a document to upload (defaults to a temporary text file)")
	pollInterval := flag.Duration("poll-interval", time.Second, "Delay between document status checks")
	processingTimeout := flag.Duration("timeout", 60*time.Second, "Maximum time allowed for each upload and processing request")
	flag.Parse()

	if *concurrency < 1 || *totalRequests < 1 {
		fmt.Fprintln(os.Stderr, "concurrency and requests must both be greater than zero")
		return 2
	}
	if *pollInterval <= 0 || *processingTimeout <= 0 {
		fmt.Fprintln(os.Stderr, "poll-interval and timeout must both be greater than zero")
		return 2
	}

	parsedURL, err := url.Parse(strings.TrimRight(*serverURL, "/"))
	if err != nil || parsedURL.Host == "" || parsedURL.RawQuery != "" || parsedURL.Fragment != "" ||
		(parsedURL.Scheme != "http" && parsedURL.Scheme != "https") {
		fmt.Fprintln(os.Stderr, "url must be an absolute HTTP or HTTPS URL")
		return 2
	}

	testFilePath := *filePath
	if testFilePath == "" {
		file, err := os.CreateTemp("", "doc-analyzer-load-test-*.txt")
		if err != nil {
			fmt.Fprintf(os.Stderr, "create temporary test document: %v\n", err)
			return 1
		}
		testFilePath = file.Name()
		if _, err := file.WriteString(sampleDocument); err != nil {
			file.Close()
			os.Remove(testFilePath)
			fmt.Fprintf(os.Stderr, "write temporary test document: %v\n", err)
			return 1
		}
		if err := file.Close(); err != nil {
			os.Remove(testFilePath)
			fmt.Fprintf(os.Stderr, "close temporary test document: %v\n", err)
			return 1
		}
		defer os.Remove(testFilePath)
	}

	fileData, err := os.ReadFile(testFilePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read test document: %v\n", err)
		return 1
	}

	config := loadTestConfig{
		baseURL:           strings.TrimRight(parsedURL.String(), "/"),
		concurrency:       *concurrency,
		totalRequests:     *totalRequests,
		pollInterval:      *pollInterval,
		processingTimeout: *processingTimeout,
		client:            &http.Client{Timeout: 30 * time.Second},
	}

	fmt.Printf("Starting performance test\n")
	fmt.Printf("   Server: %s\n", config.baseURL)
	fmt.Printf("   Concurrent Users: %d\n", config.concurrency)
	fmt.Printf("   Total Requests: %d\n\n", config.totalRequests)

	results, duration := runLoadTest(config, filepath.Base(testFilePath), fileData)
	if analyzeResults(results, duration) > 0 {
		return 1
	}
	return 0
}

func runLoadTest(config loadTestConfig, fileName string, fileData []byte) ([]TestResult, time.Duration) {
	var wg sync.WaitGroup
	results := make([]TestResult, config.totalRequests)
	requestChan := make(chan int, config.totalRequests)

	startTime := time.Now()
	for i := 0; i < config.concurrency && i < config.totalRequests; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for requestID := range requestChan {
				results[requestID] = simulateUserUpload(config, requestID, fileName, fileData)
			}
		}()
	}

	for i := 0; i < config.totalRequests; i++ {
		requestChan <- i
	}
	close(requestChan)
	wg.Wait()

	return results, time.Since(startTime)
}

func simulateUserUpload(config loadTestConfig, requestID int, fileName string, fileData []byte) TestResult {
	result := TestResult{RequestID: requestID + 1}
	ctx, cancel := context.WithTimeout(context.Background(), config.processingTimeout)
	defer cancel()

	processingStart := time.Now()
	uniqueFileName := fmt.Sprintf("load-%04d-%s", requestID+1, filepath.Base(fileName))
	docID, err := uploadDocument(ctx, config, uniqueFileName, fileData)
	result.UploadLatency = time.Since(processingStart)
	if err != nil {
		if ctx.Err() != nil {
			result.Error = fmt.Sprintf("Processing timed out after %s", config.processingTimeout)
		} else {
			result.Error = fmt.Sprintf("Upload failed: %v", err)
		}
		return result
	}

	processingStart = time.Now()
	for {
		status, err := checkStatus(ctx, config, docID)
		if err != nil {
			if ctx.Err() != nil {
				result.Error = fmt.Sprintf("Processing timed out after %s", config.processingTimeout)
			} else {
				result.Error = fmt.Sprintf("Status check failed: %v", err)
			}
			return result
		}

		switch status.Status {
		case "completed":
			result.ProcessingTime = time.Since(processingStart)
			result.Success = true
			return result
		case "failed":
			result.Error = "Document processing failed in worker"
			return result
		case "pending", "processing":
		default:
			result.Error = fmt.Sprintf("Unexpected document status %q", status.Status)
			return result
		}

		timer := time.NewTimer(config.pollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			result.Error = fmt.Sprintf("Processing timed out after %s", config.processingTimeout)
			return result
		case <-timer.C:
		}
	}
}

func uploadDocument(ctx context.Context, config loadTestConfig, fileName string, fileData []byte) (string, error) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("document", filepath.Base(fileName))
	if err != nil {
		return "", fmt.Errorf("create document form field: %w", err)
	}
	if _, err := part.Write(fileData); err != nil {
		return "", fmt.Errorf("write document form field: %w", err)
	}
	if err := writer.WriteField("prompt", "Summarize this document in one sentence."); err != nil {
		return "", fmt.Errorf("write prompt form field: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("finish upload form: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, config.baseURL+"/api/upload", body)
	if err != nil {
		return "", fmt.Errorf("create upload request: %w", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := config.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", responseError(resp)
	}

	var result UploadResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decode upload response: %w", err)
	}
	if result.DocumentID == "" {
		return "", fmt.Errorf("upload response did not include document_id")
	}
	return result.DocumentID, nil
}

func checkStatus(ctx context.Context, config loadTestConfig, docID string) (*StatusResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, config.baseURL+"/api/status/"+url.PathEscape(docID), nil)
	if err != nil {
		return nil, fmt.Errorf("create status request: %w", err)
	}

	resp, err := config.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, responseError(resp)
	}

	var result StatusResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode status response: %w", err)
	}
	if result.Status == "" {
		return nil, fmt.Errorf("status response did not include status")
	}
	return &result, nil
}

func responseError(resp *http.Response) error {
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	if err != nil {
		return fmt.Errorf("HTTP %d (could not read response body: %w)", resp.StatusCode, err)
	}
	message := strings.TrimSpace(string(body))
	if message == "" {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return fmt.Errorf("HTTP %d: %s", resp.StatusCode, message)
}

func analyzeResults(results []TestResult, duration time.Duration) int {
	var successCount, failCount int
	var totalUploadLatency, totalProcessingTime time.Duration
	var uploadLatencies, processingTimes []time.Duration

	for _, result := range results {
		if result.Success {
			successCount++
			totalUploadLatency += result.UploadLatency
			totalProcessingTime += result.ProcessingTime
			uploadLatencies = append(uploadLatencies, result.UploadLatency)
			processingTimes = append(processingTimes, result.ProcessingTime)
		} else {
			failCount++
			fmt.Printf("Request %d failed: %s\n", result.RequestID, result.Error)
		}
	}

	fmt.Printf("\nPerformance Results\n")
	fmt.Printf("   Total Duration: %v\n", duration)
	fmt.Printf("   Success Rate: %d/%d (%.1f%%)\n", successCount, len(results), float64(successCount)/float64(len(results))*100)
	fmt.Printf("   Failure Rate: %d/%d (%.1f%%)\n", failCount, len(results), float64(failCount)/float64(len(results))*100)

	if successCount == 0 {
		return failCount
	}

	fmt.Printf("\nUpload Latency (API Response Time)\n")
	fmt.Printf("   Average: %v\n", totalUploadLatency/time.Duration(successCount))
	fmt.Printf("   P95: %v\n", percentile(uploadLatencies, 0.95))

	fmt.Printf("\nProcessing Time (Upload Response to Completion)\n")
	fmt.Printf("   Average: %v\n", totalProcessingTime/time.Duration(successCount))
	fmt.Printf("   P95: %v\n", percentile(processingTimes, 0.95))
	fmt.Printf("\nThroughput: %.2f successful documents/second\n", float64(successCount)/duration.Seconds())
	return failCount
}

func percentile(values []time.Duration, percentile float64) time.Duration {
	sorted := append([]time.Duration(nil), values...)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i] < sorted[j]
	})
	index := int(math.Ceil(float64(len(sorted)) * percentile))
	if index < 1 {
		index = 1
	}
	return sorted[index-1]
}
