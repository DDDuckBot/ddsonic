package playlist

// AlbumArtPictureMaxBytes caps one embedded picture, unlike
// albumArtCacheMaxBytes, which caps the whole album-art cache. It is also
// the artwork package's per-image display limit, so a picture too large to
// display is never hashed or written to the cache (#118).
const AlbumArtPictureMaxBytes = 10 << 20
