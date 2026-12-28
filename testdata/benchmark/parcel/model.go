package parcel

const Arrived = "arrived"

type Parcel struct{ State string }
type AcceptRequest struct{ ID string }
type AcceptResponse struct{ State string }
