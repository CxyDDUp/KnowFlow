package media

import (
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"time"

	"github.com/aliyun/aliyun-oss-go-sdk/oss"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type Objects interface {
	Sign(context.Context, string, string) (string, error)
	Read(context.Context, string) (io.ReadCloser, error)
	Write(context.Context, string, Spec, io.Reader) error
	Delete(context.Context, string) error
}

type local struct {
	client *minio.Client
	signer *minio.Client
	bucket string
}
type cloud struct{ bucket *oss.Bucket }

func Open() (Objects, error) {
	provider := os.Getenv("KNOWFLOW_OBJECT_STORE")
	if provider == "" {
		return nil, nil
	}
	endpoint := os.Getenv("KNOWFLOW_OBJECT_ENDPOINT")
	name := os.Getenv("KNOWFLOW_OBJECT_BUCKET")
	access, secret := os.Getenv("KNOWFLOW_OBJECT_ACCESS"), os.Getenv("KNOWFLOW_OBJECT_SECRET")
	region := os.Getenv("KNOWFLOW_OBJECT_REGION")
	u, err := url.Parse(endpoint)
	invalid := errors.New("invalid object storage configuration")
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || name == "" || access == "" || secret == "" {
		return nil, invalid
	}
	switch provider {
	case "minio":
		if u.Scheme != "https" && u.Scheme != "http" {
			return nil, invalid
		}
		client, err := minio.New(u.Host, &minio.Options{Creds: credentials.NewStaticV4(access, secret, ""), Secure: u.Scheme == "https", Region: region, BucketLookup: minio.BucketLookupPath})
		if err != nil {
			return nil, invalid
		}
		signer := client
		if override := os.Getenv("KNOWFLOW_OBJECT_PUBLIC_ENDPOINT"); override != "" {
			public, err := url.Parse(override)
			if err != nil || public.Host == "" || public.User != nil || public.Path != "" || public.RawQuery != "" || public.Fragment != "" || region == "" || (public.Scheme != "http" && public.Scheme != "https") {
				return nil, invalid
			}
			signer, err = minio.New(public.Host, &minio.Options{Creds: credentials.NewStaticV4(access, secret, ""), Secure: public.Scheme == "https", Region: region, BucketLookup: minio.BucketLookupPath})
			if err != nil {
				return nil, invalid
			}
		}
		return local{client: client, signer: signer, bucket: name}, nil
	case "oss":
		if u.Scheme != "https" || region == "" {
			return nil, invalid
		}
		client, err := oss.New(endpoint, access, secret, oss.Region(region), oss.AuthVersion(oss.AuthV4))
		if err != nil {
			return nil, invalid
		}
		bucket, err := client.Bucket(name)
		if err != nil {
			return nil, invalid
		}
		return cloud{bucket}, nil
	}
	return nil, invalid
}

func InitBucket(ctx context.Context, objects Objects) error {
	store, ok := objects.(local)
	if !ok {
		return errors.New("init requires MinIO")
	}
	exists, err := store.client.BucketExists(ctx, store.bucket)
	if err != nil || exists {
		return err
	}
	return store.client.MakeBucket(ctx, store.bucket, minio.MakeBucketOptions{})
}

func (l local) Sign(ctx context.Context, key, mime string) (string, error) {
	u, err := l.signer.PresignedPutObject(ctx, l.bucket, key, 5*time.Minute)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}
func (l local) Read(ctx context.Context, key string) (io.ReadCloser, error) {
	obj, err := l.client.GetObject(ctx, l.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	if _, err = obj.Stat(); err != nil {
		obj.Close()
		return nil, err
	}
	return obj, nil
}
func (l local) Write(ctx context.Context, key string, s Spec, r io.Reader) error {
	_, err := l.client.PutObject(ctx, l.bucket, key, r, s.Size, minio.PutObjectOptions{ContentType: s.MIME})
	return err
}
func (l local) Delete(ctx context.Context, key string) error {
	return l.client.RemoveObject(ctx, l.bucket, key, minio.RemoveObjectOptions{})
}
func (c cloud) Sign(ctx context.Context, key, mime string) (string, error) {
	return c.bucket.SignURL(key, oss.HTTPPut, 300, oss.ContentType(mime))
}
func (c cloud) Read(ctx context.Context, key string) (io.ReadCloser, error) {
	return c.bucket.GetObject(key, oss.WithContext(ctx))
}
func (c cloud) Write(ctx context.Context, key string, s Spec, r io.Reader) error {
	return c.bucket.PutObject(key, r, oss.WithContext(ctx), oss.ContentType(s.MIME), oss.ContentLength(s.Size))
}
func (c cloud) Delete(ctx context.Context, key string) error {
	return c.bucket.DeleteObject(key, oss.WithContext(ctx))
}
