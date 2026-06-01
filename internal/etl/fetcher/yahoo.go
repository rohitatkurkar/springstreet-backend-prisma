// Package fetcher contains adapters for external data sources.
// The primary source is Yahoo Finance's unofficial v8/v10 JSON API.
//
// # Limitation note
//
// Yahoo Finance does not provide a public, documented, authenticated API.
// This package uses the same endpoints that the yfinance Python library uses.
// In production you should add retry logic, a proxy pool, and possibly switch
// to a licensed data provider (Alpha Vantage, Polygon.io, Intrinio, etc.).
// The abstraction is designed so that swapping the underlying source only
// requires replacing this file.
package fetcher

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
)

// QuoteResult is the normalised, source-agnostic market data for one ticker.
type QuoteResult struct {
	Ticker          string
	Name            string
	Price           *float64
	PreviousClose   *float64
	Volume          *int64
	MarketCap       *float64
	PERatio         *float64
	DayHigh         *float64
	DayLow          *float64
	Week52High      *float64
	Week52Low       *float64
	YTDReturnPct    *float64
	OneYrReturnPct  *float64
	ExpenseRatioPct *float64
	AUMUSD          *float64
	Currency        string
	FetchedAt       time.Time
}

// HoldingResult is one line in an ETF's top-holdings list.
type HoldingResult struct {
	Rank           int
	Ticker         string
	Name           string
	WeightPct      float64
	Sector         string
	Country        string
	AssetClass     string
	MarketValueUSD *float64
}

// YahooFetcher implements data retrieval against Yahoo Finance.
type YahooFetcher struct {
	baseURL string
	client  *http.Client
}

// New creates a new YahooFetcher with the given base URL and HTTP timeout.
func New(baseURL string, timeout time.Duration) *YahooFetcher {
	return &YahooFetcher{
		baseURL: strings.TrimRight(baseURL, "/"),
		client: &http.Client{
			Timeout: timeout,
			// Follow redirects but cap at 5 hops.
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return fmt.Errorf("too many redirects")
				}
				return nil
			},
		},
	}
}

// FetchQuote returns a QuoteResult for the given ticker symbol.
// It calls Yahoo Finance's v8 quoteSummary endpoint.
func (f *YahooFetcher) FetchQuote(ctx context.Context, ticker string) (*QuoteResult, error) {
	endpoint := fmt.Sprintf(
		"%s/v8/finance/quoteSummary/%s?modules=price,summaryDetail,defaultKeyStatistics,fundProfile,topHoldings",
		f.baseURL,
		url.PathEscape(ticker),
	)

	body, err := f.get(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("fetch quote %s: %w", ticker, err)
	}

	var raw yahooQuoteSummary
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse quote %s: %w", ticker, err)
	}

	if raw.QuoteSummary.Error != nil {
		return nil, fmt.Errorf("yahoo api error for %s: %s", ticker, raw.QuoteSummary.Error.Description)
	}
	if len(raw.QuoteSummary.Result) == 0 {
		return nil, fmt.Errorf("no data returned for %s", ticker)
	}

	res := raw.QuoteSummary.Result[0]
	q := &QuoteResult{
		Ticker:    ticker,
		Name:      stringVal(res.Price.LongName),
		Currency:  stringVal(res.Price.Currency),
		FetchedAt: time.Now().UTC(),
	}

	q.Price = floatVal(res.Price.RegularMarketPrice.Raw)
	q.PreviousClose = floatVal(res.Price.RegularMarketPreviousClose.Raw)
	q.Volume = intVal(res.Price.RegularMarketVolume.Raw)
	q.MarketCap = floatVal(res.Price.MarketCap.Raw)
	q.DayHigh = floatVal(res.Price.RegularMarketDayHigh.Raw)
	q.DayLow = floatVal(res.Price.RegularMarketDayLow.Raw)
	q.PERatio = floatVal(res.SummaryDetail.TrailingPE.Raw)
	q.Week52High = floatVal(res.SummaryDetail.FiftyTwoWeekHigh.Raw)
	q.Week52Low = floatVal(res.SummaryDetail.FiftyTwoWeekLow.Raw)
	q.YTDReturnPct = floatVal(res.DefaultKeyStatistics.YTDReturn.Raw)
	q.OneYrReturnPct = floatVal(res.DefaultKeyStatistics.AnnualReturnNavY1.Raw)
	q.ExpenseRatioPct = floatVal(res.FundProfile.Fees.AnnualReportExpenseRatio.Raw)
	q.AUMUSD = floatVal(res.DefaultKeyStatistics.TotalAssets.Raw)

	log.Debug().Str("ticker", ticker).Float64("price", ptrOrZero(q.Price)).Msg("quote fetched")
	return q, nil
}

// FetchHoldings returns the top-N holdings list for an ETF.
// Yahoo Finance returns holdings under the "topHoldings" module.
func (f *YahooFetcher) FetchHoldings(ctx context.Context, ticker string, limit int) ([]HoldingResult, error) {
	endpoint := fmt.Sprintf(
		"%s/v8/finance/quoteSummary/%s?modules=topHoldings",
		f.baseURL,
		url.PathEscape(ticker),
	)

	body, err := f.get(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("fetch holdings %s: %w", ticker, err)
	}

	var raw yahooQuoteSummary
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse holdings %s: %w", ticker, err)
	}

	if raw.QuoteSummary.Error != nil {
		return nil, fmt.Errorf("yahoo api error for %s: %s", ticker, raw.QuoteSummary.Error.Description)
	}
	if len(raw.QuoteSummary.Result) == 0 {
		return nil, fmt.Errorf("no holdings data for %s", ticker)
	}

	th := raw.QuoteSummary.Result[0].TopHoldings
	var results []HoldingResult

	for i, h := range th.Holdings {
		if limit > 0 && i >= limit {
			break
		}
		results = append(results, HoldingResult{
			Rank:      i + 1,
			Ticker:    stringVal(h.Symbol),
			Name:      stringVal(h.HoldingName),
			WeightPct: ptrOrZero(floatVal(h.HoldingPercent.Raw)) * 100,
		})
	}

	log.Debug().Str("ticker", ticker).Int("count", len(results)).Msg("holdings fetched")
	return results, nil
}

// ─── HTTP helper ──────────────────────────────────────────────────────────────

func (f *YahooFetcher) get(ctx context.Context, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}

	// Yahoo Finance returns 429 if the User-Agent looks automated; mimic a browser.
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept", "application/json")

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, endpoint)
	}

	return io.ReadAll(resp.Body)
}

// ─── Yahoo Finance response structs (unofficial API shapes) ──────────────────

type yahooQuoteSummary struct {
	QuoteSummary struct {
		Result []yahooResult `json:"result"`
		Error  *yahooError   `json:"error"`
	} `json:"quoteSummary"`
}

type yahooError struct {
	Description string `json:"description"`
}

type yahooResult struct {
	Price                 yahooPrice                 `json:"price"`
	SummaryDetail         yahooSummaryDetail         `json:"summaryDetail"`
	DefaultKeyStatistics  yahooDefaultKeyStatistics  `json:"defaultKeyStatistics"`
	FundProfile           yahooFundProfile           `json:"fundProfile"`
	TopHoldings           yahooTopHoldings           `json:"topHoldings"`
}

type yahooRawFloat struct {
	Raw *float64 `json:"raw"`
}

type yahooRawInt struct {
	Raw *int64 `json:"raw"`
}

type yahooPrice struct {
	LongName                   *string       `json:"longName"`
	Currency                   *string       `json:"currency"`
	RegularMarketPrice          yahooRawFloat `json:"regularMarketPrice"`
	RegularMarketPreviousClose  yahooRawFloat `json:"regularMarketPreviousClose"`
	RegularMarketVolume         yahooRawInt   `json:"regularMarketVolume"`
	MarketCap                   yahooRawFloat `json:"marketCap"`
	RegularMarketDayHigh        yahooRawFloat `json:"regularMarketDayHigh"`
	RegularMarketDayLow         yahooRawFloat `json:"regularMarketDayLow"`
}

type yahooSummaryDetail struct {
	TrailingPE       yahooRawFloat `json:"trailingPE"`
	FiftyTwoWeekHigh yahooRawFloat `json:"fiftyTwoWeekHigh"`
	FiftyTwoWeekLow  yahooRawFloat `json:"fiftyTwoWeekLow"`
}

type yahooDefaultKeyStatistics struct {
	YTDReturn         yahooRawFloat `json:"ytdReturn"`
	AnnualReturnNavY1 yahooRawFloat `json:"annualReturnNavY1"`
	TotalAssets       yahooRawFloat `json:"totalAssets"`
}

type yahooFundProfile struct {
	Fees struct {
		AnnualReportExpenseRatio yahooRawFloat `json:"annualReportExpenseRatio"`
	} `json:"feesExpensesInvestment"`
}

type yahooTopHoldings struct {
	Holdings []struct {
		Symbol         *string       `json:"symbol"`
		HoldingName    *string       `json:"holdingName"`
		HoldingPercent yahooRawFloat `json:"holdingPercent"`
	} `json:"holdings"`
}

// ─── Pointer helpers ──────────────────────────────────────────────────────────

func floatVal(f *float64) *float64 { return f }
func intVal(i *int64) *int64       { return i }

func stringVal(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func ptrOrZero(f *float64) float64 {
	if f == nil {
		return 0
	}
	return *f
}
