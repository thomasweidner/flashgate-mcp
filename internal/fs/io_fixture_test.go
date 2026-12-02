package fs

import (
	"context"
	"io"
)

// BindObservedIOFixture configures one request on a registry with a native
// acquisition observer. This entry point exists only in the filesystem tests.
func BindObservedIOFixture(ctx context.Context, beforeNative func(string),
	transfer func(string, io.Writer) io.Writer, afterClose, afterEffect func(string) error,
) context.Context {
	return context.WithValue(ctx, observedIOFixtureKey{}, func(f *LocalFileSystem) {
		f.beforeNative = beforeNative
		f.beforeTransfer = transfer
		f.afterClose = afterClose
		f.afterEffect = afterEffect
	})
}
