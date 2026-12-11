package api

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"google.golang.org/protobuf/types/known/emptypb"
)

var csvHeader = []string{"amount", "category", "description", "date"}

func (h *Handlers) ImportCSV(w http.ResponseWriter, r *http.Request) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "text/csv" {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be text/csv")
		return
	}
	workers, err := importWorkers(r)
	if err != nil {
		writeInputError(w, err)
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	if err != nil {
		writeInputError(w, err)
		return
	}
	reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(body, []byte("\uFEFF"))))
	header, err := reader.Read()
	if err != nil || !slices.Equal(header, csvHeader) {
		writeError(w, http.StatusBadRequest, "invalid CSV header: expected "+strings.Join(csvHeader, ","))
		return
	}

	batch := importBatch{workers: workers, failures: []importError{}}
	for count := 0; ; count++ {
		if writeTimeoutError(w, r.Context().Err()) {
			return
		}
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		var parseError *csv.ParseError
		if err != nil {
			if !errors.As(err, &parseError) || !errors.Is(err, csv.ErrFieldCount) {
				writeInputError(w, fmt.Errorf("invalid CSV: %w", err))
				return
			}
		}
		if count == maxImportItems {
			writeImportTooManyItems(w)
			return
		}
		if parseError != nil {
			batch.reject(parseError.StartLine, parseError.Err)
			continue
		}
		line, _ := reader.FieldPos(0)
		amount, err := strconv.ParseInt(record[0], 10, 64)
		if err != nil {
			batch.reject(line, errors.New("amount must be an integer"))
			continue
		}
		batch.add(line, CreateTransactionRequest{
			Amount:      amount,
			Category:    record[1],
			Description: record[2],
			Date:        record[3],
		})
	}
	h.writeImportResult(w, r, batch)
}

func (h *Handlers) ExportCSV(w http.ResponseWriter, r *http.Request) {
	res, err := h.ledger.ListTransactions(r.Context(), &emptypb.Empty{})
	if err != nil {
		writeRPCError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="transactions.csv"`)
	if err := writeTransactionsCSV(w, NewTransactionResponses(res.GetTransactions())); err != nil {
		log.Printf("export transactions: %v", err)
	}
}

func writeTransactionsCSV(w io.Writer, transactions []TransactionResponse) error {
	writer := csv.NewWriter(w)
	if err := writer.Write(csvHeader); err != nil {
		return err
	}
	for _, tx := range transactions {
		if err := writer.Write([]string{
			strconv.FormatInt(tx.Amount, 10),
			spreadsheetText(tx.Category),
			spreadsheetText(tx.Description),
			tx.Date,
		}); err != nil {
			return fmt.Errorf("transaction %d: %w", tx.ID, err)
		}
	}
	writer.Flush()
	return writer.Error()
}

func spreadsheetText(value string) string {
	if strings.HasPrefix(value, "\t") || strings.HasPrefix(value, "\r") || strings.HasPrefix(value, "\n") {
		return "'" + value
	}
	trimmed := strings.TrimLeftFunc(value, unicode.IsSpace)
	first, _ := utf8.DecodeRuneInString(trimmed)
	if strings.ContainsRune("=+-@＝＋－＠", first) {
		return "'" + value
	}
	return value
}
