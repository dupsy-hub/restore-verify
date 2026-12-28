package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Backup is one backup file in the bucket.
type Backup struct {
	Key      string    `json:"key"`
	Size     int64     `json:"size_bytes"`
	Modified time.Time `json:"modified"`
}

// Storage is the S3 bucket that holds the backups.
type Storage struct {
	client *s3.Client
	bucket string
}

// NewStorage connects to any S3-compatible storage: AWS S3, SeaweedFS and others.
func NewStorage(endpoint, bucket, accessKey, secretKey string) *Storage {
	client := s3.New(s3.Options{
		BaseEndpoint: aws.String(endpoint),
		Region:       "us-east-1",
		Credentials:  credentials.NewStaticCredentialsProvider(accessKey, secretKey, ""),
		UsePathStyle: true, // bucket in the path, not in the host name
	})
	return &Storage{client: client, bucket: bucket}
}

// List returns every backup under prefix.
func (s *Storage) List(ctx context.Context, prefix string) ([]Backup, error) {
	var backups []Backup
	pages := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(s.bucket),
		Prefix: aws.String(prefix),
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("listing %s/%s: %w", s.bucket, prefix, err)
		}
		for _, o := range page.Contents {
			backups = append(backups, Backup{
				Key:      aws.ToString(o.Key),
				Size:     aws.ToInt64(o.Size),
				Modified: aws.ToTime(o.LastModified),
			})
		}
	}
	return backups, nil
}

// Download copies one backup to a local file.
func (s *Storage) Download(ctx context.Context, key, path string) error {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("downloading %s: %w", key, err)
	}
	defer out.Body.Close()

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, out.Body); err != nil {
		f.Close()
		return fmt.Errorf("downloading %s: %w", key, err)
	}
	return f.Close()
}

// Newest picks the latest backup whose name ends with suffix. The names hold
// the time in UTC (shop-20261228T130439Z.dump), so the largest name is the
// newest one, whatever the storage says about upload times.
func Newest(backups []Backup, suffix string) (Backup, error) {
	var newest Backup
	for _, b := range backups {
		if strings.HasSuffix(b.Key, suffix) && b.Key > newest.Key {
			newest = b
		}
	}
	if newest.Key == "" {
		return newest, errors.New("no backup found")
	}
	return newest, nil
}
