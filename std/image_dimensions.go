package std

import al "github.com/dizelbox-netizen/atomloom"

const imageDimensionLimit int64 = 1_000_000_000

func registerImageDimensions(r *al.Registry) error {
	return add(r, "image.contain_dimensions", al.Ports{
		"width": al.Int, "height": al.Int, "box_width": al.Int, "box_height": al.Int, "upscale": al.Bool,
	}, al.Object, imageContainDimensions)
}

func imageContainDimensions(in al.Inputs) (any, error) {
	w, h := in["width"].(int64), in["height"].(int64)
	bw, bh := in["box_width"].(int64), in["box_height"].(int64)
	for _, d := range [...]int64{w, h, bw, bh} {
		if d <= 0 {
			return bad()
		}
		if d > imageDimensionLimit {
			return nil, al.Reject(al.Limit)
		}
	}
	if in["upscale"].(bool) || w > bw || h > bh {
		// Inputs are bounded so cross-products and scale numerators fit int64.
		if bw*h <= bh*w {
			w, h = bw, max(int64(1), h*bw/w)
		} else {
			w, h = max(int64(1), w*bh/h), bh
		}
	}
	return al.Inputs{"width": w, "height": h}, nil
}
