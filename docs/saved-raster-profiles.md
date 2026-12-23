# Supplied PAM, XBM and SGI raster profiles

Pure supplied data and typed sample arrays; no execution, file access or
rendering. Canonical padded Base64 for binary formats, raw/text ≤256 KiB,
JSON ≤1 MiB, ≤65536 samples/bits, whole refusal/cancellation.

* `image.decode_pam_raw_samples(bytes_base64)` /
  `image.encode_pam_raw_samples(image)`: P7 PAM header WIDTH/HEIGHT/DEPTH/
  MAXVAL/TUPLTYPE and ENDHDR, unique required fields, ASCII LF/CRLF lines,
  comments, exact payload. Tuple types BLACKANDWHITE, BLACKANDWHITE_ALPHA
  (max1), GRAYSCALE, GRAYSCALE_ALPHA, RGB, RGB_ALPHA, depth1..4, max1..65535,
  8-bit or big-endian16 samples. Object `{width,height,channels,max_sample,
  tuple_type,samples}` row-major interleaved exact integers. Writer canonical
  LF headers and preserves values; no scaling or color interpretation.
* `image.decode_xbm_bitmap(text)` /
  `image.encode_xbm_bitmap(image)`: restricted X11 bitmap C-source data
  syntax only, exact two same-name #define width/height and static unsigned
  char (optional const) same-name _bits[] initializer of two-digit hex byte
  literals; no arbitrary C code, macros, comments, or execution. ASCII
  identifier, positive dimensions, exact LSB-first packed byte rows with
  unused bits zero, object `{name,width,height,bits}` integer bits in
  row-major layout. Canonical writer lowercase hex and wrapped literal rows.
* `image.decode_sgi_raw_samples(bytes_base64)` /
  `image.encode_sgi_raw_samples(image)`: restricted SGI RGB raster header
  magic474, uncompressed storage, 8/16-bit big-endian channels1..4, dimension
  2 (one channel) or3, valid positive size and sample min/max range, standard
  colormap0, reserved padding zero. Planar bottom-up disk rows, object
  `{width,height,channels,bytes_per_channel,min_sample,max_sample,samples}`
  top-down interleaved exact integers. Writer canonical empty name, no RLE
  or color map processing.

Editable PAM and XBM formulas and independent struct/bit byte oracle under
`examples/saved-raster-profiles`.
