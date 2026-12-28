package library

const Renewed = "renewed"

type Loan struct{ State string }
type RenewRequest struct{ ID string }
type RenewResponse struct{ State string }
