module holdoutv2/logging

go 1.27.5

require (
	go.uber.org/zap v1.28.0
	holdoutv2/harness v0.0.0
)

require go.uber.org/multierr v1.10.0 // indirect

replace holdoutv2/harness => ../harness
