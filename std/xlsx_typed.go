package std

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

const xlsxTypedMaxInteger int64 = 999999999999999

func registerXLSXTyped(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "worksheet.encode_xlsx_typed", Version: "1.0.0",
			Inputs: al.Ports{"sheet": al.String, "columns": al.Records, "rows": al.Records},
			Output: al.String, Effect: al.Pure,
		},
		Apply: encodeXLSXTyped,
	})
}

func encodeXLSXTyped(ctx context.Context, in al.Inputs) (any, error) {
	return encodeXLSXCells(ctx, in, true)
}
