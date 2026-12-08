package migrations

import "embed"

//go:embed *.sql
var Files embed.FS

//go:embed lineages/peripherals/*.sql
var PeripheralHistory embed.FS
