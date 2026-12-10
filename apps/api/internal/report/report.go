package report

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"sort"

	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/httputil"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/transaction"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Handler struct {
	txSvc *transaction.Service
}

func NewHandler(txSvc *transaction.Service) *Handler {
	return &Handler{txSvc: txSvc}
}

type CategoryTotal struct {
	CategoryName string `json:"category_name"`
	TotalCents   int64  `json:"total_cents"`
	Count        int    `json:"count"`
}

func (h *Handler) Export(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}

	format := c.DefaultQuery("format", "json")
	f := transaction.ListFilter{
		UserID:    userID,
		Month:     c.Query("month"),
		StartDate: c.Query("start_date"),
		EndDate:   c.Query("end_date"),
		Type:      c.Query("type"),
		Source:    c.Query("source"),
		Status:    c.Query("status"),
		Query:     c.Query("q"),
		Limit:     500,
	}
	if v := c.Query("account_id"); v != "" {
		if id, err := uuid.Parse(v); err == nil {
			f.AccountID = &id
		}
	}
	if v := c.Query("category_id"); v != "" {
		if id, err := uuid.Parse(v); err == nil {
			f.CategoryID = &id
		}
	}

	txs, err := h.txSvc.List(c.Request.Context(), f)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao gerar relatório")
		return
	}

	var totalIncome, totalExpense int64
	catMap := make(map[string]*CategoryTotal)
	for _, t := range txs {
		if t.Type == "income" && !t.IsReimbursement {
			totalIncome += t.AmountCents
		} else if t.Type == "expense" {
			totalExpense += t.AmountCents
			name := "Sem categoria"
			if t.CategoryName != nil {
				name = *t.CategoryName
			}
			ct, exists := catMap[name]
			if !exists {
				ct = &CategoryTotal{CategoryName: name}
				catMap[name] = ct
			}
			ct.TotalCents += t.AmountCents
			ct.Count++
		} else if t.Type == "income" && t.IsReimbursement {
			totalExpense -= t.AmountCents
			if t.CategoryName != nil {
				name := *t.CategoryName
				if ct, exists := catMap[name]; exists {
					ct.TotalCents -= t.AmountCents
				}
			}
		}
	}
	if totalExpense < 0 {
		totalExpense = 0
	}

	catTotals := make([]CategoryTotal, 0, len(catMap))
	for _, ct := range catMap {
		if ct.TotalCents < 0 {
			ct.TotalCents = 0
		}
		catTotals = append(catTotals, *ct)
	}
	sort.Slice(catTotals, func(i, j int) bool {
		return catTotals[i].TotalCents > catTotals[j].TotalCents
	})

	if format == "csv" {
		var buf bytes.Buffer
		// UTF-8 BOM for Excel compatibility
		buf.Write([]byte{0xEF, 0xBB, 0xBF})
		w := csv.NewWriter(&buf)
		w.Comma = ';'
		_ = w.Write([]string{"Data", "Descrição", "Tipo", "Categoria", "Conta", "Origem", "Status", "Valor (R$)"})
		for _, t := range txs {
			cat := ""
			if t.CategoryName != nil {
				cat = *t.CategoryName
			}
			sign := ""
			if t.Type == "expense" {
				sign = "-"
			}
			val := fmt.Sprintf("%s%.2f", sign, float64(t.AmountCents)/100.0)
			_ = w.Write([]string{
				t.OccurredAt,
				t.Description,
				t.Type,
				cat,
				t.AccountName,
				t.Source,
				t.Status,
				val,
			})
		}
		_ = w.Write([]string{})
		_ = w.Write([]string{"Resumo por Categoria", "Qtd", "Total (R$)"})
		for _, ct := range catTotals {
			_ = w.Write([]string{
				ct.CategoryName,
				fmt.Sprintf("%d", ct.Count),
				fmt.Sprintf("%.2f", float64(ct.TotalCents)/100.0),
			})
		}
		w.Flush()

		c.Header("Content-Disposition", "attachment; filename=\"jfinance-relatorio.csv\"")
		c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"total_income_cents":  totalIncome,
		"total_expense_cents": totalExpense,
		"net_cents":           totalIncome - totalExpense,
		"by_category":         catTotals,
		"transactions":        txs,
	})
}
