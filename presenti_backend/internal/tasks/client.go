package tasks

import (
	"context"
	"time"

	"github.com/hibiken/asynq"
)

type Client struct {
	client *asynq.Client
}

func NewClient(redisURL string) (*Client, error) {
	opt, err := asynq.ParseRedisURI(redisURL)
	if err != nil {
		return nil, err
	}

	return &Client{
		client: asynq.NewClient(opt),
	}, nil
}

func (c *Client) SendEmail(
	ctx context.Context,
	taskId string,
	emailType string,
	to, subject, body string,
	isHTML bool,
) (*asynq.TaskInfo, error) {
	task, err := NewEmailTask(emailType, taskId, to, subject, body, isHTML)
	if err != nil {
		return nil, err
	}

	taskInfo, err := c.client.EnqueueContext(
		ctx,
		task,
		asynq.Queue(QueueEmails),
		asynq.TaskID(taskId),
		asynq.MaxRetry(10),
		asynq.Timeout(4*time.Minute),
	)

	return taskInfo, err
}

func (c *Client) EnqueueFaceAnalyze(
	ctx context.Context,
	verificationID string,
) (*asynq.TaskInfo, error) {
	task, err := NewFaceAnalyzeTask(verificationID)
	if err != nil {
		return nil, err
	}

	return c.client.EnqueueContext(
		ctx,
		task,
		asynq.Queue(QueueFace),
		asynq.TaskID("face:"+verificationID),
		asynq.MaxRetry(2),
		asynq.Timeout(60*time.Second),
	)
}

func (c *Client) Close() error {
	return c.client.Close()
}
