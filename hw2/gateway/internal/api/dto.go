package api

import ledgerv1 "gateway/ledger/v1"

type CreateTransactionRequest struct {
	Amount      int64  `json:"amount"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Date        string `json:"date"`
}

type TransactionResponse struct {
	ID          int64  `json:"id"`
	Amount      int64  `json:"amount"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Date        string `json:"date"`
}

type CreateBudgetRequest struct {
	Category string `json:"category"`
	Limit    int64  `json:"limit"`
}

type BudgetResponse struct {
	Category string `json:"category"`
	Limit    int64  `json:"limit"`
}

type CategoryTotalResponse struct {
	Category          string   `json:"category"`
	Total             int64    `json:"total"`
	BudgetLimit       *int64   `json:"budget_limit,omitempty"`
	BudgetUsedPercent *float64 `json:"budget_used_percent,omitempty"`
}

type ReportSummaryResponse struct {
	From       string                  `json:"from"`
	To         string                  `json:"to"`
	Total      int64                   `json:"total"`
	Categories []CategoryTotalResponse `json:"categories"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

func (r CreateTransactionRequest) proto() *ledgerv1.CreateTransactionRequest {
	return &ledgerv1.CreateTransactionRequest{
		Amount:      r.Amount,
		Category:    r.Category,
		Description: r.Description,
		Date:        r.Date,
	}
}

func NewTransactionResponse(tx *ledgerv1.Transaction) TransactionResponse {
	return TransactionResponse{
		ID:          tx.GetId(),
		Amount:      tx.GetAmount(),
		Category:    tx.GetCategory(),
		Description: tx.GetDescription(),
		Date:        tx.GetDate(),
	}
}

func NewTransactionResponses(txs []*ledgerv1.Transaction) []TransactionResponse {
	resp := make([]TransactionResponse, 0, len(txs))
	for _, tx := range txs {
		resp = append(resp, NewTransactionResponse(tx))
	}
	return resp
}

func NewBudgetResponse(b *ledgerv1.Budget) BudgetResponse {
	return BudgetResponse{Category: b.GetCategory(), Limit: b.GetLimit()}
}

func NewBudgetResponses(bs []*ledgerv1.Budget) []BudgetResponse {
	resp := make([]BudgetResponse, 0, len(bs))
	for _, b := range bs {
		resp = append(resp, NewBudgetResponse(b))
	}
	return resp
}

func NewReportSummaryResponse(s *ledgerv1.ReportSummaryResponse) ReportSummaryResponse {
	resp := ReportSummaryResponse{
		From:       s.GetFrom(),
		To:         s.GetTo(),
		Total:      s.GetTotal(),
		Categories: make([]CategoryTotalResponse, 0, len(s.GetCategories())),
	}
	for _, c := range s.GetCategories() {
		resp.Categories = append(resp.Categories, CategoryTotalResponse{
			Category:          c.GetCategory(),
			Total:             c.GetTotal(),
			BudgetLimit:       c.BudgetLimit,
			BudgetUsedPercent: c.BudgetUsedPercent,
		})
	}
	return resp
}
