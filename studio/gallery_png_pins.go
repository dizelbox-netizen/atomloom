package studio

import (
	pngpixelcrop "github.com/dizelbox-netizen/atomloom/examples/png-pixel-crop"
	pngpreparation "github.com/dizelbox-netizen/atomloom/examples/png-preparation"
	rasterpixelresize "github.com/dizelbox-netizen/atomloom/examples/raster-pixel-resize"
)

func pngPreparationSample() (string, string) { return pngpreparation.Fixture() }
func pngCropSample() (string, string)        { return pngpixelcrop.Fixture() }
func pngResizeSample() (string, string)      { return rasterpixelresize.Fixture() }
