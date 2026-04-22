# Archivematica S3 Checksum Reader

Read-only CLI tools for Archivematica S3 storage: export object metadata and checksum fields to CSV, and compute local CRC64/NVME checksums for comparison.

This tool only reads checksums already stored in S3-compatible object storage. It does not calculate new checksums.
It is read-only against S3-compatible storage: it lists objects and reads metadata only.
It does not write, copy, or delete objects.

## Quick Start

1. Download the release asset for your platform from GitHub Releases.

   On Linux, you can also install the Debian or RPM package from the same release page.

2. Confirm the available flags:

```bash
am-s3-get-checksums --help
```

3. Export checksums from your bucket:

```bash
am-s3-get-checksums \
  -endpoint-url https://s3.amazonaws.com \
  -bucket my-bucket \
  -path aip \
  -out checksums.csv
```

The GitHub release publishes both binaries as separate assets:

- `am-s3-get-checksums`
- `crc64nvmesum`

Linux releases also include `.deb` and `.rpm` packages for both binaries.

If you want to build from source instead of using a release asset, see the optional build section at the end of this page.

## CLI Overview

Required inputs:

| Category | Inputs |
| --- | --- |
| Required | `-endpoint-url` or the positional endpoint argument, `-bucket` or the positional bucket argument |
| Prompted | `-access-key-id`, `-secret-access-key` |
| Optional | `-region`, `-path`, `-vendor`, `-path-style`, `-checksum-mode`, `-out` |

If `-access-key-id` or `-secret-access-key` is omitted, the program prompts for it. The secret is hidden while typing.

Stdout export:

```bash
am-s3-get-checksums \
  -endpoint-url https://s3.amazonaws.com \
  -bucket my-bucket \
  -out -
```

The positional form is still supported:

```bash
am-s3-get-checksums https://s3.amazonaws.com my-bucket -out checksums.csv
```

Run `am-s3-get-checksums --help` for the full flag list and examples.

If you prefer an explicit install path, `make install` places the binary in `/usr/local/bin/am-s3-get-checksums` by default.

## CRC64/NVME Helper

The repository also includes a small local-file checksum helper:

```bash
make build-checksum
./crc64nvmesum /path/to/local-file
```

The helper prints the CRC64/NVME checksum in base64, which matches the checksum value S3 exposes for objects that return `ChecksumCRC64NVME`.
It shows progress by default, accepts `--quiet` to suppress it, and `--no-color` to force plain output.
With progress enabled, the checksum is written to stderr so the terminal output stays ordered; use `--quiet` if you want stdout only.

## Archivematica Mapping

These options mirror Archivematica Storage Service fields:

- `S3 Endpoint URL` -> `-endpoint-url`
- `Access Key ID` -> `-access-key-id`
- `Secret Access Key` -> `-secret-access-key`
- `Region` -> `-region`
- `S3 Bucket` -> `-bucket`
- `Path` / relative path -> `-path`

Supported aliases:

- `-endpoint` -> `-endpoint-url`
- `-access-key` -> `-access-key-id`
- `-secret-key` -> `-secret-access-key`
- `-prefix` -> `-path`
- `-vendor` is optional and only needed when you want a preset or endpoint inference

## Checksums

- The CSV always includes the raw checksum columns returned by the backend
- `-out -` writes the CSV to standard output instead of a file

Raw checksum columns are:

- `checksum_crc32`
- `checksum_crc32c`
- `checksum_crc64nvme`
- `checksum_sha1`
- `checksum_sha256`

## Vendor Presets

Supported presets:

- `aws`
- `backblaze-b2`
- `ovh-s3`
- `azure-netapp-files`
- `minio`

Preset behavior:

- `-vendor` is optional
- `-vendor aws` derives `s3.amazonaws.com` or `s3.<region>.amazonaws.com`
- `-vendor backblaze-b2` derives `https://s3.<region>.backblazeb2.com`
- `-vendor ovh-s3` derives `https://s3.<region>.io.cloud.ovh.us`
- `-vendor azure-netapp-files` is for Azure NetApp Files Object REST API and expects an explicit endpoint URL
- `-vendor minio` keeps path-style addressing on and expects an explicit endpoint
- If you pass an AWS, Backblaze B2, or OVH endpoint directly, the tool infers the matching preset automatically
- Azure Blob Storage itself does not provide an official S3 endpoint; use `azure-netapp-files` only for Azure's S3-compatible Object REST API or another S3 gateway.

## Behavior

- `-path` is the bucket prefix where Archivematica stores AIPs
- `-path-style=true` keeps requests compatible with most S3-compatible vendors
- `-checksum-mode=false` skips the checksum-mode request if your backend rejects it
- The tool uses path-style requests by default for non-AWS S3-compatible vendors
- Objects whose keys end with `/` are skipped as directory markers
- If an object has no stored checksum metadata, checksum columns are empty
- If `HeadObject` with checksum mode is rejected, the tool retries with plain `HEAD`
- Each row includes an `error` column when object metadata cannot be read cleanly
- Checksums are object-level metadata; there is no bucket-level checksum summary in this tool

## Output

The CSV always includes:

- object key
- version ID
- last modified
- size
- storage class
- ETag
- content type and encoding
- checksum type
- server-side encryption fields
- object lock fields
- serialized `Metadata`
- raw checksum columns:
  - `checksum_crc32`
  - `checksum_crc32c`
  - `checksum_crc64nvme`
  - `checksum_sha1`
  - `checksum_sha256`

## Examples

AWS:

```bash
am-s3-get-checksums \
  -vendor aws \
  -bucket my-bucket \
  -access-key-id AKIA... \
  -secret-access-key ... \
  -out checksums.csv
```

Backblaze B2:

```bash
am-s3-get-checksums \
  -vendor backblaze-b2 \
  -region us-west-004 \
  -bucket my-bucket \
  -out checksums.csv
```

OVH:

```bash
am-s3-get-checksums \
  -vendor ovh-s3 \
  -region gra \
  -bucket my-bucket \
  -out checksums.csv
```

MinIO:

```bash
am-s3-get-checksums \
  -vendor minio \
  -endpoint-url https://minio.example.com:9000 \
  -bucket my-bucket \
  -out checksums.csv
```

Azure NetApp Files:

```bash
am-s3-get-checksums \
  -vendor azure-netapp-files \
  -endpoint-url https://<your-bucket-endpoint-IP-or-FQDN> \
  -bucket my-bucket \
  -out checksums.csv
```

## Build From Source

If you want to build the binaries locally instead of using GitHub Releases:

```bash
make build
make build-checksum
```

To install them under `/usr/local/bin`:

```bash
sudo make install
sudo make install-checksum
```
