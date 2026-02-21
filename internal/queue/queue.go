package queue

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

const queueKey = "himym:jobs"

type Queue struct {
	client *redis.Client
}

func New(addr string) (*Queue, error) {
	client := redis.NewClient(&redis.Options{
		Addr: addr,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		return nil, err
	}

	return &Queue{client: client}, nil
}

// Enqueue pushes a job ID onto the queue.
func (q *Queue) Enqueue(ctx context.Context, jobID string) error {
	return q.client.RPush(ctx, queueKey, jobID).Err()
}

// Dequeue blocks until a job ID is available. Returns the job ID.
func (q *Queue) Dequeue(ctx context.Context, timeout time.Duration) (string, error) {
	result, err := q.client.BLPop(ctx, timeout, queueKey).Result()
	if err != nil {
		return "", err
	}
	// BLPop returns [key, value]
	return result[1], nil
}

func (q *Queue) Close() error {
	return q.client.Close()
}
