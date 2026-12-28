package library

import "net/http"

func RenewHandler(s LoanStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		result := Renew(s, RenewRequest{ID: r.PathValue("id")})
		_, _ = w.Write([]byte(result.State))
	}
}

func Register(mux *http.ServeMux, s LoanStore) {
	mux.HandleFunc("POST /loans/{id}/renew", RenewHandler(s))
}

func NewAPI() http.Handler {
	mux := http.NewServeMux()
	Register(mux, LoanMap{})
	return mux
}
