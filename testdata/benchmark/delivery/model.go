package delivery

const Delivered = "delivered"

type Delivery struct{ State string }
type ConfirmRequest struct{ ID string }
type ConfirmResponse struct{ State string }
