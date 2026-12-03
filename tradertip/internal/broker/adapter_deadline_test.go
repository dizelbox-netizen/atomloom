package broker

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/russianinvestments/invest-api-go-sdk/retry"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestAdapterDeadlineSDKRetryAudit(t *testing.T) {
	interceptor := retry.UnaryClientInterceptor(retry.WithMax(3), retry.WithCodes(codes.Unavailable, codes.Internal, codes.Canceled), retry.WithBackoff(func(context.Context, uint) time.Duration { return 0 }))
	for _, disabled := range []bool{false, true} {
		calls := 0
		var opts []grpc.CallOption
		if disabled {
			opts = append(opts, retry.WithMax(0))
		}
		err := interceptor(context.Background(), "/sandbox/PostSandboxOrder", nil, nil, nil, func(context.Context, string, interface{}, interface{}, *grpc.ClientConn, ...grpc.CallOption) error {
			calls++
			return status.Error(codes.Unavailable, "synthetic uncertain acceptance")
		}, opts...)
		want := 3
		if disabled {
			want = 1
		}
		if status.Code(err) != codes.Unavailable || calls != want {
			t.Fatalf("SDK retry behavior differs: disabled=%v calls=%d error=%v", disabled, calls, err)
		}
		fmt.Printf("ADAPTER_RETRY_AUDIT disabled=%v invocations=%d\n", disabled, calls)
	}
}
