package worker

import (
	"net/http"
	"testing"
	"time"
)

func TestGroqRetryDelay(t *testing.T) {
	tests := []struct {
		name    string
		headers http.Header
		body    string
		retry   int
		want    time.Duration
	}{
		{
			name: "Retry-After header",
			headers: http.Header{
				"Retry-After": []string{"2.5"},
			},
			want: 2500 * time.Millisecond,
		},
		{
			name: "Groq retry message",
			headers: make(http.Header),
			body:    `{"error":{"message":"Please try again in 11.34s."}}`,
			want:    11340 * time.Millisecond,
		},
		{
			name: "token reset header",
			headers: http.Header{
				"X-Ratelimit-Reset-Tokens": []string{"3.5s"},
			},
			want: 3500 * time.Millisecond,
		},
		{
			name:    "exponential fallback",
			headers: make(http.Header),
			retry:   2,
			want:    4 * time.Second,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := groqRetryDelay(test.headers, []byte(test.body), test.retry); got != test.want {
				t.Fatalf("groqRetryDelay() = %s, want %s", got, test.want)
			}
		})
	}
}
