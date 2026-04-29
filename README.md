# Camelot Forge

Manifest-to-QR encoder/decoder. Compresses a file with zlib, encodes via ASCII85,
prefixes with `!CAMELOT-V1!`, and renders to a scannable QR PNG. Decode reverses
the pipeline.

## Build

```bash
go mod tidy
go build -o camelot-forge .
```

## Usage

```bash
# Encode (defaults to <name>.qr.png)
./camelot-forge -mode encode -in camelot_manifest.sh

# Decode (defaults to <name>.recovered)
./camelot-forge -mode decode -in camelot_manifest.qr.png -out manifest.sh

# Custom QR size
./camelot-forge -mode encode -in manifest.sh -size 2048
```

## Flags

| Flag | Default | Description |
|---|---|---|
| `-mode` | `encode` | `encode` or `decode` |
| `-in` | *(required)* | Input file (manifest for encode, PNG for decode) |
| `-out` | *(derived)* | Output path |
| `-size` | `1024` | QR image side length in pixels (encode only) |
| `-version` | | Print version and exit |

## Capacity Bands

ECC level is chosen automatically based on payload size, preferring the
strongest level that still fits:

| Payload | ECC | Recovery |
|---|---|---|
| ≤ 1273 B | High | ~30% |
| ≤ 2331 B | Medium | ~15% |
| ≤ 2953 B | Low | ~7% |
| > 2953 B | — | rejected with capacity error |

## Round-Trip Verification

```bash
./camelot-forge -mode encode -in manifest.sh -out m.png
./camelot-forge -mode decode -in m.png -out recovered.sh
diff manifest.sh recovered.sh   # exits 0
```
