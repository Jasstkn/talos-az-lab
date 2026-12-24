package lifecycle

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestSuspensionFailsClosed(t *testing.T) {
	tests := []struct {
		name      string
		responses []string
		want      bool
		wantError bool
	}{
		{"missing container", []string{`{"exists":false}`}, false, true},
		{"invalid response", []string{`{}`}, false, true},
		{"not suspended", []string{`{"exists":true}`, `{"exists":false}`}, false, false},
		{"suspended", []string{`{"exists":true}`, `{"exists":true}`}, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			i := 0
			got, err := Suspended(context.Background(), "storage123", func(_ context.Context, args ...string) ([]byte, error) {
				if i >= len(tt.responses) {
					t.Fatal("unexpected Azure call")
				}
				response := tt.responses[i]
				i++
				return []byte(response), nil
			})
			if got != tt.want || (err != nil) != tt.wantError {
				t.Fatalf("got suspended=%v err=%v", got, err)
			}
		})
	}
	if _, err := Suspended(context.Background(), "BAD/name", func(context.Context, ...string) ([]byte, error) {
		t.Fatal("invalid account reached Azure")
		return nil, nil
	}); err == nil {
		t.Fatal("invalid account was accepted")
	}
	if _, err := Suspended(context.Background(), "storage123", func(context.Context, ...string) ([]byte, error) {
		return nil, errors.New("access denied")
	}); err == nil {
		t.Fatal("Azure errors must block deployment")
	}
}

func TestSuspendUsesConditionalCreate(t *testing.T) {
	calls := 0
	err := Suspend(context.Background(), "storage123", func(_ context.Context, args ...string) ([]byte, error) {
		calls++
		switch calls {
		case 1:
			return []byte(`{"exists":true}`), nil
		case 2:
			return []byte(`{"exists":false}`), nil
		case 3:
			joined := strings.Join(args, " ")
			if !strings.Contains(joined, "--if-none-match *") || !strings.Contains(joined, marker) {
				t.Fatalf("marker was not conditionally created: %s", joined)
			}

			return nil, nil
		default:
			t.Fatal("unexpected Azure call")
			return nil, nil
		}
	})
	if err != nil || calls != 3 {
		t.Fatalf("suspension failed: %v", err)
	}
}

func TestResumeUsesOriginalMarkerVersion(t *testing.T) {
	calls := 0
	az := func(_ context.Context, args ...string) ([]byte, error) {
		calls++
		switch calls {
		case 1, 2:
			return []byte(`{"exists":true}`), nil
		case 3:
			return []byte(`"initial-etag"`), nil
		case 4:
			if !strings.Contains(strings.Join(args, " "), "--if-match initial-etag") {
				t.Fatal("resume must use the marker version captured before deployment")
			}
			return nil, nil
		default:
			t.Fatal("unexpected Azure call")
			return nil, nil
		}
	}
	version, err := SuspensionVersion(context.Background(), "storage123", az)
	if err != nil {
		t.Fatal(err)
	}
	if err := Resume(context.Background(), "storage123", version, az); err != nil || calls != 4 {
		t.Fatalf("resume failed: %v", err)
	}
}
