# FITS primary integer images, NetCDF classic variable and Sun raster

Pure supplied bytes and typed values only; no file access, computation from
models, rendering, measurement, physical or external actions. Canonical padded
Base64, raw ≤256 KiB, JSON ≤1 MiB, whole refusal and cancellation.

* `file.decode_fits_integer_image(bytes_base64)` /
  `file.encode_fits_integer_image(image)`: restricted standard FITS primary
  image, printable 80-byte cards SIMPLE=T, BITPIX8/16/32/64, NAXIS1..8 and
  positive exact NAXISn in order, optional COMMENT/HISTORY/blank cards then END,
  space padding through 2880-byte header blocks, exact integer big-endian
  payload and zero data padding to block boundary. No extensions, scaling,
  blank-pixel convention or other metadata. Object `{bitpix,shape,values}`,
  shape in FITS axis order and values in file order (axis1 fastest), uint8
  or signed int16/int32/int64, ≤65536 values and raw byte cap. Writer emits
  canonical cards, no scientific interpretation.
* `file.decode_netcdf_classic_integer_variable(bytes_base64)` /
  `file.encode_netcdf_classic_integer_variable(variable)`: CDF-1 classic
  single fixed-size integer variable, no global/variable attributes, no
  records/unlimited dimensions. ≤8 ordered unique named positive dimensions,
  names restricted ASCII identifiers, scalar supported. Variable dim IDs
  exactly dimension order, exact header-end data offset, vsize padded to
  four bytes, zero name/data padding. `{name,dimensions:[{name,length}],
  kind,values}` kind int8/int16/int32, signed big-endian, ≤65536 values,
  exact shape product and data order; no scaling/missing value convention.
* `image.decode_sun_raster_rgb24(bytes_base64)` /
  `image.encode_sun_raster_rgb24(image)`: Sun raster magic 0x59a66a95,
  24-bit noncompressed type1 standard BGR or type3 RGB, exact payload length,
  even scanline stride and zero row padding, no colormap. Object
  `{width,height,order,rgb_base64}` with order bgr/rgb for disk, canonical
  interleaved RGB returned regardless; ≤65536 samples. No color conversion
  other than channel arrangement.

Editable FITS and NetCDF formulas and independent struct/card oracle under
`examples/saved-scientific-frames`.
