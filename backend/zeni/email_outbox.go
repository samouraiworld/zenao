package zeni

type OrderEmailKind string

const (
	OrderEmailKindPurchaseConfirmation OrderEmailKind = "purchase_confirmation"
	OrderEmailKindOrderTickets         OrderEmailKind = "order_tickets"
)

type OrderEmailStatus string

const (
	OrderEmailStatusPending OrderEmailStatus = "pending"
	OrderEmailStatusSent    OrderEmailStatus = "sent"
	OrderEmailStatusFailed  OrderEmailStatus = "failed"
)

type OrderEmailOutboxItem struct {
	OrderID       string
	EmailKind     OrderEmailKind
	Status        OrderEmailStatus
	Attempts      int
	NextAttemptAt int64
	LeaseUntil    int64
	LastError     string
	CreatedAt     int64
	SentAt        *int64
}
