// Package packs contains pure validation helpers that describe a resource
// pack's chunking: checking the sizes advertised in a pack data-info packet and
// the bounds of an individual chunk. The actual pack downloading in kaxiom is
// done by gophertunnel's resource pack cache (see internal/relay/packcache.go).
package packs

import "math"

// DataInfo is the result of validating the sizes advertised in a resource pack
// data-info packet ("data_info" operation of the logic bundle).
type DataInfo struct {
	// Valid is true when the advertised chunk count is positive and the
	// compressed size is not negative.
	Valid bool
	// AdvertisedCount is the chunk count announced by the server (0 when out of range).
	AdvertisedCount int32
	// CalculatedCount is ceil(compressedSize / maxChunkSize) (0 when not computable).
	CalculatedCount int32
	// Mismatch is true when both counts are positive and differ.
	Mismatch bool
}

// CheckDataInfo reproduces the "data_info" operation: given the advertised
// chunk count, the maximum chunk size and the compressed pack size, it reports
// whether the advertisement is valid and whether the advertised chunk count
// matches the one calculated from the sizes.
func CheckDataInfo(advertised, maxChunkSize, compressedSize int64) DataInfo {
	advertisedCount := int32(0)
	if advertised >= 0 && advertised <= math.MaxInt32 {
		advertisedCount = int32(advertised)
	}
	calculated := int64(0)
	if maxChunkSize > 0 && compressedSize > 0 {
		calculated = (compressedSize + maxChunkSize - 1) / maxChunkSize
	}
	calculatedCount := int32(0)
	if calculated > 0 && calculated <= math.MaxInt32 {
		calculatedCount = int32(calculated)
	}
	valid := advertisedCount > 0 && compressedSize >= 0
	mismatch := advertisedCount > 0 && calculatedCount > 0 && advertisedCount != calculatedCount
	return DataInfo{
		Valid:           valid,
		AdvertisedCount: advertisedCount,
		CalculatedCount: calculatedCount,
		Mismatch:        mismatch,
	}
}

// Chunk bounds result codes ("chunk_bounds" operation).
const (
	ChunkOK       int32 = 0
	ChunkBadIndex int32 = 1
	ChunkBadRange int32 = 2
)

// ChunkBounds reproduces the "chunk_bounds" operation: it validates that a
// chunk index is inside [0, totalChunks) and that [offset, offset+length) lies
// inside [0, totalSize). It returns ChunkOK, ChunkBadIndex or ChunkBadRange.
func ChunkBounds(chunkIndex, totalChunks int32, offset int64, length int32, totalSize int64) int32 {
	if chunkIndex < 0 || chunkIndex >= totalChunks {
		return ChunkBadIndex
	}
	if length < 0 || offset < 0 || totalSize < 0 || offset > totalSize-int64(length) {
		return ChunkBadRange
	}
	return ChunkOK
}
