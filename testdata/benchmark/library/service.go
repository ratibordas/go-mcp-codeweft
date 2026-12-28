package library

type LoanStore interface {
	Save(string, Loan)
}

type LoanMap map[string]Loan

func (m LoanMap) Save(id string, item Loan) { m[id] = item }

func Renew(s LoanStore, req RenewRequest) RenewResponse {
	item := Loan{State: Renewed}
	s.Save(req.ID, item)
	return RenewResponse{State: item.State}
}
