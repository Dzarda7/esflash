package cli

import (
	"fmt"
	"os"

	"github.com/Dzarda7/esflash/internal/flasher"
)

var progressLineActive bool

func defaultProgress(event flasher.ProgressEvent) {
	if event.Message != "" {
		if progressLineActive {
			fmt.Fprintln(os.Stderr)
			progressLineActive = false
		}
		fmt.Fprintln(os.Stderr, event.Message)
		return
	}

	if event.Total == 0 {
		if event.Operation != "" && event.Done {
			fmt.Fprintf(os.Stderr, "%s: done\n", event.Operation)
		}
		return
	}

	percent := uint64(0)
	if event.Current >= event.Total {
		percent = 100
	} else {
		percent = (event.Current * 100) / event.Total
	}

	if event.Done {
		if event.RateKbit > 0 {
			fmt.Fprintf(os.Stderr, "\r%s: 100%% (%d/%d bytes) %.1f kbit/s\n", event.Operation, event.Total, event.Total, event.RateKbit)
		} else {
			fmt.Fprintf(os.Stderr, "\r%s: 100%% (%d/%d bytes)\n", event.Operation, event.Total, event.Total)
		}
		progressLineActive = false
		return
	}
	if event.RateKbit > 0 {
		fmt.Fprintf(os.Stderr, "\r%s: %3d%% (%d/%d bytes) %.1f kbit/s", event.Operation, percent, event.Current, event.Total, event.RateKbit)
	} else {
		fmt.Fprintf(os.Stderr, "\r%s: %3d%% (%d/%d bytes)", event.Operation, percent, event.Current, event.Total)
	}
	progressLineActive = true
}
