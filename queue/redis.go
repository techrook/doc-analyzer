package queue

import (
	"context"
	"log"
	"time"

	"doc-analyzer/config"
	"github.com/redis/go-redis/v9"
)

var RedisClient *redis.Client
var Ctx = context.Background()
const QueueName = "doc_analysis_queue"

func ConnectRedis() {
	opts, err := redis.ParseURL(config.AppConfig.RedisURL)
	if err != nil {
		log.Fatalf("Failed to parse Redis URL: %v", err)
	}

	RedisClient = redis.NewClient(opts)

	if err := RedisClient.Ping(Ctx).Err(); err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	log.Println("Connected to Redis!")
}

func EnqueueJob(docID string) error {
	return RedisClient.LPush(Ctx, QueueName, docID).Err()
}

func DequeueJob() (string, error) {
	// BRPOP blocks for 5 seconds waiting for a job
	result, err := RedisClient.BRPop(Ctx, 5*time.Second, QueueName).Result()
	if err != nil {
		return "", err // Returns error if timeout (no jobs)
	}
	return result[1], nil
}