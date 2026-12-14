package app

import (
	"context"

	"github.com/jmoiron/sqlx"

	"mauzo/internal/core/audit"
	"mauzo/internal/modules/pos"
	"mauzo/internal/modules/syncmon"
)

// syncHandler builds the back-office offline-sync module; refused uploads
// are replayed through the till API's own recording path.
func syncHandler(conn *sqlx.DB, auditW *audit.Writer, posSvc *pos.Service) *syncmon.Handler {
	svc := syncmon.NewService(syncmon.NewRepo(conn))
	svc.BindReplayer(posReplayer{posSvc})
	return syncmon.NewHandler(svc, auditW)
}

// posReplayer adapts pos.Service to syncmon.Replayer.
type posReplayer struct{ svc *pos.Service }

func (p posReplayer) ReplayDeadLetter(ctx context.Context, tenantID uint64, publicID string) (syncmon.ReplayResult, error) {
	ack, err := p.svc.ReplayDeadLetter(ctx, tenantID, publicID)
	if err != nil {
		return syncmon.ReplayResult{}, err
	}
	return syncmon.ReplayResult{Status: ack.Status, SaleID: ack.SaleID, ReceiptNo: ack.ReceiptNo,
		Code: ack.Code, Message: ack.Message, Conflicts: ack.Conflicts}, nil
}
