// Fix C12: //go:embed no permite rutas con ".."; debe residir junto a los *.sql
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
