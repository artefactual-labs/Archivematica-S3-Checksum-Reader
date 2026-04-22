package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"golang.org/x/term"
)

type objectRow struct {
	Key                string
	VersionID          string
	LastModified       string
	Size               int64
	StorageClass       string
	ETag               string
	ContentType        string
	ContentEncoding    string
	ContentLanguage    string
	CacheControl       string
	ContentDisposition string
	Expires            string
	AcceptRanges       string
	DeleteMarker       bool
	PartsCount         int32
	ChecksumType       string
	ChecksumCRC32      string
	ChecksumCRC32C     string
	ChecksumCRC64NVME  string
	ChecksumSHA1       string
	ChecksumSHA256     string
	MetadataJSON       string
	ServerSideEnc      string
	SSEKMSKeyID        string
	WebsiteRedirect    string
	ObjectLockMode     string
	ObjectLockHold     string
	ObjectLockUntil    string
	RequestCharged     string
	Error              string
}

type vendorPreset struct {
	Name           string
	UsePathStyle   bool
	Endpoint       func(region string) string
	RegionRequired bool
}

var vendorPresets = map[string]vendorPreset{
	"": {
		Name:         "generic",
		UsePathStyle: true,
	},
	"aws": {
		Name:         "AWS",
		UsePathStyle: false,
		Endpoint: func(region string) string {
			if region == "" || region == "us-east-1" {
				return "https://s3.amazonaws.com"
			}
			return "https://s3." + region + ".amazonaws.com"
		},
	},
	"backblaze": {
		Name:           "Backblaze B2",
		UsePathStyle:   true,
		RegionRequired: true,
		Endpoint: func(region string) string {
			return "https://s3." + region + ".backblazeb2.com"
		},
	},
	"backblaze-b2": {
		Name:           "Backblaze B2",
		UsePathStyle:   true,
		RegionRequired: true,
		Endpoint: func(region string) string {
			return "https://s3." + region + ".backblazeb2.com"
		},
	},
	"b2": {
		Name:           "Backblaze B2",
		UsePathStyle:   true,
		RegionRequired: true,
		Endpoint: func(region string) string {
			return "https://s3." + region + ".backblazeb2.com"
		},
	},
	"ovh": {
		Name:           "OVH S3 Storage",
		UsePathStyle:   true,
		RegionRequired: true,
		Endpoint: func(region string) string {
			return "https://s3." + region + ".io.cloud.ovh.us"
		},
	},
	"ovh-s3": {
		Name:           "OVH S3 Storage",
		UsePathStyle:   true,
		RegionRequired: true,
		Endpoint: func(region string) string {
			return "https://s3." + region + ".io.cloud.ovh.us"
		},
	},
	"ovhcloud": {
		Name:           "OVH S3 Storage",
		UsePathStyle:   true,
		RegionRequired: true,
		Endpoint: func(region string) string {
			return "https://s3." + region + ".io.cloud.ovh.us"
		},
	},
	"azure-netapp-files": {
		Name:         "Azure NetApp Files Object REST API",
		UsePathStyle: true,
	},
	"azure-anf": {
		Name:         "Azure NetApp Files Object REST API",
		UsePathStyle: true,
	},
	"anf": {
		Name:         "Azure NetApp Files Object REST API",
		UsePathStyle: true,
	},
	"minio": {
		Name:         "MinIO",
		UsePathStyle: true,
	},
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet(binaryName(), flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {
		printUsage()
	}

	endpointURL := fs.String("endpoint-url", "", "S3 endpoint URL, for example https://s3.amazonaws.com or https://minio.example.com")
	fs.StringVar(endpointURL, "endpoint", "", "alias for -endpoint-url")
	accessKeyID := fs.String("access-key-id", "", "Access key ID")
	fs.StringVar(accessKeyID, "access-key", "", "alias for -access-key-id")
	secretAccessKey := fs.String("secret-access-key", "", "Secret access key")
	fs.StringVar(secretAccessKey, "secret-key", "", "alias for -secret-access-key")
	bucket := fs.String("bucket", "", "S3 bucket")
	region := fs.String("region", "us-east-1", "Region used for signing")
	outFile := fs.String("out", "checksums.csv", "Output CSV file, or - for stdout")
	pathPrefix := fs.String("path", "", "Optional bucket path prefix")
	fs.StringVar(pathPrefix, "prefix", "", "alias for -path")
	vendor := fs.String("vendor", "", "Vendor preset: aws, backblaze-b2, ovh-s3, azure-netapp-files, minio")
	pathStyle := fs.String("path-style", "auto", "Path-style addressing: auto, true, or false")
	checksumMode := fs.Bool("checksum-mode", true, "Request checksum headers before plain HEAD")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return usageError(err)
	}

	rest := fs.Args()
	if *endpointURL == "" && len(rest) > 0 {
		*endpointURL = rest[0]
		rest = rest[1:]
	}
	if *bucket == "" && len(rest) > 0 {
		*bucket = rest[0]
		rest = rest[1:]
	}
	if len(rest) > 0 {
		return fmt.Errorf("unexpected arguments: %v", rest)
	}

	preset, err := resolveVendor(*vendor)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*vendor) == "" {
		if inferred, ok := inferVendorFromEndpoint(*endpointURL); ok {
			preset = inferred
		}
	}

	if *endpointURL == "" && preset.Endpoint != nil {
		if preset.RegionRequired && strings.TrimSpace(*region) == "" {
			return fmt.Errorf("vendor %q requires -region or an explicit -endpoint-url", *vendor)
		}
		*endpointURL = preset.Endpoint(strings.TrimSpace(*region))
	}

	if *endpointURL == "" || *bucket == "" {
		return fmt.Errorf("endpoint URL and bucket are required; use --help for usage")
	}

	resolvedPathStyle, err := resolvePathStyle(*pathStyle, preset.UsePathStyle)
	if err != nil {
		return err
	}

	endpointValue, err := normalizeEndpoint(*endpointURL)
	if err != nil {
		return err
	}

	accessKey := strings.TrimSpace(*accessKeyID)
	if accessKey == "" {
		accessKey, err = prompt("Access key ID: ", false)
		if err != nil {
			return err
		}
	}

	secretKey := strings.TrimSpace(*secretAccessKey)
	if secretKey == "" {
		secretKey, err = prompt("Secret access key: ", true)
		if err != nil {
			return err
		}
	}

	if accessKey == "" || secretKey == "" {
		return fmt.Errorf("access key and secret key are required")
	}
	fmt.Fprintln(os.Stderr)

	ctx := context.Background()
	client, err := newClient(ctx, *region, endpointValue, accessKey, secretKey, resolvedPathStyle)
	if err != nil {
		return err
	}

	var output io.Writer = os.Stdout
	var closeFile func() error
	if *outFile != "-" {
		file, err := os.Create(*outFile)
		if err != nil {
			return err
		}
		output = file
		closeFile = file.Close
		defer closeFile()
	}

	writer := csv.NewWriter(output)
	defer writer.Flush()

	header := buildHeader()
	if err := writer.Write(header); err != nil {
		return err
	}

	paginator := s3.NewListObjectsV2Paginator(client, &s3.ListObjectsV2Input{
		Bucket: aws.String(*bucket),
		Prefix: aws.String(*pathPrefix),
	})

	var total int
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return err
		}
		for _, obj := range page.Contents {
			key := aws.ToString(obj.Key)
			if isDirectoryMarker(key) {
				continue
			}
			row := fetchObjectRow(ctx, client, *bucket, key, *checksumMode)
			if err := writer.Write(row.toCSV()); err != nil {
				return err
			}
			total++
		}
	}

	writer.Flush()
	if err := writer.Error(); err != nil {
		return err
	}

	if *outFile == "-" {
		fmt.Fprintf(os.Stderr, "wrote %d rows to stdout\n", total)
	} else {
		fmt.Fprintf(os.Stderr, "wrote %d rows to %s\n", total, *outFile)
	}
	return nil
}

func buildHeader() []string {
	return []string{
		"key",
		"version_id",
		"last_modified",
		"size",
		"storage_class",
		"etag",
		"content_type",
		"content_encoding",
		"content_language",
		"cache_control",
		"content_disposition",
		"expires",
		"accept_ranges",
		"delete_marker",
		"parts_count",
		"checksum_type",
		"checksum_algorithm",
		"checksum",
		"server_side_encryption",
		"ssekms_key_id",
		"website_redirect_location",
		"object_lock_mode",
		"object_lock_legal_hold_status",
		"object_lock_retain_until_date",
		"request_charged",
		"metadata_json",
		"error",
		"checksum_crc32",
		"checksum_crc32c",
		"checksum_crc64nvme",
		"checksum_sha1",
		"checksum_sha256",
	}
}

func newClient(ctx context.Context, region, endpoint, accessKey, secretKey string, usePathStyle bool) (*s3.Client, error) {
	cfg, err := config.LoadDefaultConfig(ctx,
		config.WithRegion(region),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(accessKey, secretKey, "")),
	)
	if err != nil {
		return nil, err
	}

	endpoint = strings.TrimSpace(endpoint)
	return s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(endpoint)
		o.UsePathStyle = usePathStyle
	}), nil
}

func fetchObjectRow(ctx context.Context, client *s3.Client, bucket, key string, checksumMode bool) objectRow {
	input := &s3.HeadObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	}
	if checksumMode {
		input.ChecksumMode = s3types.ChecksumModeEnabled
	}

	out, err := client.HeadObject(ctx, input)
	if err != nil && checksumMode {
		out, err = client.HeadObject(ctx, &s3.HeadObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(key),
		})
	}
	if err != nil {
		return objectRow{Key: key, Error: err.Error()}
	}

	metaJSON, err := json.Marshal(out.Metadata)
	if err != nil {
		return objectRow{Key: key, Error: err.Error()}
	}

	row := objectRow{
		Key:                key,
		VersionID:          aws.ToString(out.VersionId),
		Size:               aws.ToInt64(out.ContentLength),
		StorageClass:       string(out.StorageClass),
		ETag:               trimQuotes(aws.ToString(out.ETag)),
		ContentType:        aws.ToString(out.ContentType),
		ContentEncoding:    aws.ToString(out.ContentEncoding),
		ContentLanguage:    aws.ToString(out.ContentLanguage),
		CacheControl:       aws.ToString(out.CacheControl),
		ContentDisposition: aws.ToString(out.ContentDisposition),
		AcceptRanges:       aws.ToString(out.AcceptRanges),
		DeleteMarker:       aws.ToBool(out.DeleteMarker),
		PartsCount:         aws.ToInt32(out.PartsCount),
		ChecksumType:       string(out.ChecksumType),
		ChecksumCRC32:      aws.ToString(out.ChecksumCRC32),
		ChecksumCRC32C:     aws.ToString(out.ChecksumCRC32C),
		ChecksumCRC64NVME:  aws.ToString(out.ChecksumCRC64NVME),
		ChecksumSHA1:       aws.ToString(out.ChecksumSHA1),
		ChecksumSHA256:     aws.ToString(out.ChecksumSHA256),
		MetadataJSON:       string(metaJSON),
		ServerSideEnc:      string(out.ServerSideEncryption),
		SSEKMSKeyID:        aws.ToString(out.SSEKMSKeyId),
		WebsiteRedirect:    aws.ToString(out.WebsiteRedirectLocation),
		ObjectLockMode:     string(out.ObjectLockMode),
		ObjectLockHold:     string(out.ObjectLockLegalHoldStatus),
		RequestCharged:     string(out.RequestCharged),
	}

	if out.LastModified != nil {
		row.LastModified = out.LastModified.UTC().Format(time.RFC3339Nano)
	}
	if out.Expires != nil {
		row.Expires = out.Expires.UTC().Format(time.RFC3339Nano)
	}
	if out.ObjectLockRetainUntilDate != nil {
		row.ObjectLockUntil = out.ObjectLockRetainUntilDate.UTC().Format(time.RFC3339Nano)
	}

	return row
}

func (r objectRow) toCSV() []string {
	row := []string{
		r.Key,
		r.VersionID,
		r.LastModified,
		fmt.Sprintf("%d", r.Size),
		r.StorageClass,
		r.ETag,
		r.ContentType,
		r.ContentEncoding,
		r.ContentLanguage,
		r.CacheControl,
		r.ContentDisposition,
		r.Expires,
		r.AcceptRanges,
		fmt.Sprintf("%t", r.DeleteMarker),
		fmt.Sprintf("%d", r.PartsCount),
		r.ChecksumType,
		"",
		"",
		r.ServerSideEnc,
		r.SSEKMSKeyID,
		r.WebsiteRedirect,
		r.ObjectLockMode,
		r.ObjectLockHold,
		r.ObjectLockUntil,
		r.RequestCharged,
		r.MetadataJSON,
		r.Error,
		r.ChecksumCRC32,
		r.ChecksumCRC32C,
		r.ChecksumCRC64NVME,
		r.ChecksumSHA1,
		r.ChecksumSHA256,
	}
	return row
}

func prompt(label string, secret bool) (string, error) {
	fmt.Fprint(os.Stderr, label)
	if secret {
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}
	var value string
	if _, err := fmt.Fscanln(os.Stdin, &value); err != nil {
		return "", err
	}
	return strings.TrimSpace(value), nil
}

func trimQuotes(v string) string {
	return strings.Trim(v, `"`)
}

func normalizeEndpoint(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", fmt.Errorf("endpoint cannot be empty")
	}
	if !strings.Contains(value, "://") {
		value = "https://" + value
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return "", fmt.Errorf("invalid endpoint URL %q: %w", raw, err)
	}
	if parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("invalid endpoint URL %q", raw)
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func isDirectoryMarker(key string) bool {
	return strings.HasSuffix(strings.TrimSpace(key), "/")
}

func resolveVendor(raw string) (vendorPreset, error) {
	key := strings.ToLower(strings.TrimSpace(raw))
	if key == "" {
		return vendorPresets[""], nil
	}
	preset, ok := vendorPresets[key]
	if !ok {
		return vendorPreset{}, fmt.Errorf("unknown vendor %q; supported values are aws, backblaze-b2, ovh-s3, azure-netapp-files, and minio", raw)
	}
	return preset, nil
}

func resolvePathStyle(raw string, defaultValue bool) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return defaultValue, nil
	case "true", "1", "yes", "on":
		return true, nil
	case "false", "0", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("invalid -path-style value %q; use auto, true, or false", raw)
	}
}

func inferVendorFromEndpoint(endpoint string) (vendorPreset, bool) {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || parsed.Host == "" {
		return vendorPreset{}, false
	}
	host := strings.ToLower(parsed.Host)
	switch {
	case strings.Contains(host, ".amazonaws.com"):
		return vendorPresets["aws"], true
	case strings.Contains(host, ".backblazeb2.com"):
		return vendorPresets["backblaze-b2"], true
	case strings.Contains(host, ".io.cloud.ovh.us"), strings.Contains(host, ".io.cloud.ovh.net"), strings.Contains(host, ".perf.cloud.ovh.us"), strings.Contains(host, ".perf.cloud.ovh.net"):
		return vendorPresets["ovh-s3"], true
	default:
		return vendorPreset{}, false
	}
}

func usageError(err error) error {
	return fmt.Errorf("%w\nusage: %s [flags] <endpoint-url> <bucket>", err, binaryName())
}

func printUsage() {
	name := binaryName()
	fmt.Fprintln(os.Stderr, "Usage:")
	fmt.Fprintf(os.Stderr, "  %s [flags] <endpoint-url> <bucket>\n", name)
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "Read-only:")
	fmt.Fprintln(os.Stderr, "  Lists objects and reads object metadata only. No write, copy, or delete operations.")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "Archivematica example:")
	fmt.Fprintf(os.Stderr, "  %s -endpoint-url https://s3.amazonaws.com -bucket my-bucket -path aip -out checksums.csv\n", name)
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "Stdout export:")
	fmt.Fprintf(os.Stderr, "  %s -endpoint-url https://s3.amazonaws.com -bucket my-bucket -out -\n", name)
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "Required:")
	fmt.Fprintln(os.Stderr, "  -endpoint-url       S3 endpoint URL")
	fmt.Fprintln(os.Stderr, "  -bucket             S3 bucket")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "Prompted:")
	fmt.Fprintln(os.Stderr, "  -access-key-id      Access key ID")
	fmt.Fprintln(os.Stderr, "  -secret-access-key  Secret access key")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "Optional:")
	fmt.Fprintln(os.Stderr, "  -region             Region used for signing")
	fmt.Fprintln(os.Stderr, "  -path               Bucket path prefix")
	fmt.Fprintln(os.Stderr, "  -vendor             aws, backblaze-b2, ovh-s3, azure-netapp-files, minio")
	fmt.Fprintln(os.Stderr, "  -out                Output CSV file, or - for stdout")
	fmt.Fprintln(os.Stderr, "  -path-style         auto, true, or false")
	fmt.Fprintln(os.Stderr, "  -checksum-mode      Request checksum headers before plain HEAD")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "Aliases:")
	fmt.Fprintln(os.Stderr, "  -endpoint -> -endpoint-url")
	fmt.Fprintln(os.Stderr, "  -access-key -> -access-key-id")
	fmt.Fprintln(os.Stderr, "  -secret-key -> -secret-access-key")
	fmt.Fprintln(os.Stderr, "  -prefix -> -path")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "Notes:")
	fmt.Fprintln(os.Stderr, "  - The CSV always includes the raw checksum columns returned by the backend.")
	fmt.Fprintln(os.Stderr, "  - Objects whose keys end with / are skipped as directory markers.")
	fmt.Fprintln(os.Stderr, "  - If an AWS, Backblaze B2, or OVH endpoint is provided, the vendor preset is inferred automatically.")
	fmt.Fprintln(os.Stderr, "  - Azure Blob Storage does not provide an official S3 endpoint; azure-netapp-files is for Azure NetApp Files Object REST API only.")
}

func binaryName() string {
	return "am-s3-get-checksums"
}
