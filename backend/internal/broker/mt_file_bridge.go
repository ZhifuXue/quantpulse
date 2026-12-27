package broker

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"quantpulse/internal/types"
)

var mtFileMu sync.Mutex

// DetectMTCommonDirs returns candidate MetaQuotes Common/Files directories across Windows, macOS Wine/CrossOver, and Linux Wine.
func DetectMTCommonDirs(override string) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	if override != "" {
		add(override)
	}

	if appData := os.Getenv("APPDATA"); appData != "" {
		add(filepath.Join(appData, "MetaQuotes", "Terminal", "Common", "Files"))
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		add(filepath.Join(home, "AppData", "Roaming", "MetaQuotes", "Terminal", "Common", "Files"))
		add(filepath.Join(home, "Library", "Application Support", "net.metaquotes.wine.metatrader4", "drive_c", "users", "crossover", "AppData", "Roaming", "MetaQuotes", "Terminal", "Common", "Files"))
		add(filepath.Join(home, "Library", "Application Support", "net.metaquotes.wine.metatrader5", "drive_c", "users", "crossover", "AppData", "Roaming", "MetaQuotes", "Terminal", "Common", "Files"))
		add(filepath.Join(home, "Library", "Application Support", "MetaTrader 4", "Bottles", "metatrader4", "drive_c", "users", "crossover", "AppData", "Roaming", "MetaQuotes", "Terminal", "Common", "Files"))
		add(filepath.Join(home, "Library", "Application Support", "MetaTrader 5", "Bottles", "metatrader5", "drive_c", "users", "crossover", "AppData", "Roaming", "MetaQuotes", "Terminal", "Common", "Files"))
		if user := os.Getenv("USER"); user != "" {
			add(filepath.Join(home, ".wine", "drive_c", "users", user, "AppData", "Roaming", "MetaQuotes", "Terminal", "Common", "Files"))
		}
		for _, pat := range []string{
			filepath.Join(home, "Library", "Application Support", "*MetaTrader*", "*", "drive_c", "users", "*", "AppData", "Roaming", "MetaQuotes", "Terminal", "Common", "Files"),
			filepath.Join(home, "Library", "Application Support", "CrossOver", "Bottles", "*", "drive_c", "users", "*", "AppData", "Roaming", "MetaQuotes", "Terminal", "Common", "Files"),
		} {
			if hits, err := filepath.Glob(pat); err == nil {
				for _, h := range hits {
					add(h)
				}
			}
		}
	}
	return out
}

// FindActiveMTCommonDir locates the best Common/Files directory (preferring one that already contains the EA state file or exists on disk).
func FindActiveMTCommonDir(mtVer, override string) (string, bool) {
	stateName := mtStateFilename(mtVer)
	cands := DetectMTCommonDirs(override)
	firstExisting := ""
	for _, dir := range cands {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			if firstExisting == "" {
				firstExisting = dir
			}
			if _, err2 := os.Stat(filepath.Join(dir, stateName)); err2 == nil {
				return dir, true
			}
		}
	}
	return firstExisting, false
}

// DetectMTExpertsDirs locates all local MQL4/Experts or MQL5/Experts directories for 1-click EA installation.
func DetectMTExpertsDirs(mtVer string) []string {
	sub := "MQL5"
	if strings.EqualFold(mtVer, "mt4") {
		sub = "MQL4"
	}
	seen := make(map[string]bool)
	var out []string
	addIfDir := func(p string) {
		clean := filepath.Clean(p)
		if seen[clean] {
			return
		}
		if st, err := os.Stat(clean); err == nil && st.IsDir() {
			seen[clean] = true
			out = append(out, clean)
		}
	}

	var termRoots []string
	if appData := os.Getenv("APPDATA"); appData != "" {
		termRoots = append(termRoots, filepath.Join(appData, "MetaQuotes", "Terminal"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		termRoots = append(termRoots,
			filepath.Join(home, "AppData", "Roaming", "MetaQuotes", "Terminal"),
			filepath.Join(home, "Library", "Application Support", "net.metaquotes.wine.metatrader4", "drive_c", "users", "crossover", "AppData", "Roaming", "MetaQuotes", "Terminal"),
			filepath.Join(home, "Library", "Application Support", "net.metaquotes.wine.metatrader5", "drive_c", "users", "crossover", "AppData", "Roaming", "MetaQuotes", "Terminal"),
		)
		for _, pat := range []string{
			filepath.Join(home, "Library", "Application Support", "*MetaTrader*", "*", "drive_c", "users", "*", "AppData", "Roaming", "MetaQuotes", "Terminal"),
			filepath.Join(home, "Library", "Application Support", "CrossOver", "Bottles", "*", "drive_c", "users", "*", "AppData", "Roaming", "MetaQuotes", "Terminal"),
		} {
			if hits, err := filepath.Glob(pat); err == nil {
				termRoots = append(termRoots, hits...)
			}
		}
	}

	for _, root := range termRoots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || strings.EqualFold(e.Name(), "Common") || strings.EqualFold(e.Name(), "Community") || strings.EqualFold(e.Name(), "Help") {
				continue
			}
			addIfDir(filepath.Join(root, e.Name(), sub, "Experts"))
		}
	}
	return out
}

// DeployEmbeddedEA installs the embedded .mq4 or .mq5 bridge script into all detected local MT4/MT5 Experts directories
// and attempts silent compilation via MetaEditor if found on Windows.
func DeployEmbeddedEA(mtVer, filename, content string) ([]string, int, error) {
	if strings.TrimSpace(content) == "" {
		return nil, 0, fmt.Errorf("未找到内置 %s 插件内容", filename)
	}
	dirs := DetectMTExpertsDirs(mtVer)
	if len(dirs) == 0 {
		return nil, 0, nil
	}
	var deployed []string
	compiled := 0
	for _, dir := range dirs {
		dst := filepath.Join(dir, filename)
		if err := os.WriteFile(dst, []byte(content), 0o644); err != nil {
			continue
		}
		deployed = append(deployed, dst)

		// Attempt silent MetaEditor compile on Windows if terminal origin.txt reveals MetaEditor path
		if runtime.GOOS == "windows" {
			termDir := filepath.Dir(filepath.Dir(dir))
			originBytes, err := os.ReadFile(filepath.Join(termDir, "origin.txt"))
			if err == nil {
				originRoot := strings.TrimSpace(strings.ReplaceAll(string(originBytes), "\x00", ""))
				for _, ed := range []string{"metaeditor64.exe", "metaeditor.exe"} {
					edPath := filepath.Join(originRoot, ed)
					if _, serr := os.Stat(edPath); serr == nil {
						ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
						cmd := exec.CommandContext(ctx, edPath, "/compile:"+dst, "/log")
						configureBackgroundCmd(cmd)
						_ = cmd.Run()
						cancel()
						compiled++
						break
					}
				}
			}
		}
	}
	return deployed, compiled, nil
}

func mtStateFilename(mtVer string) string {
	if strings.EqualFold(mtVer, "mt4") {
		return "quantpulse_mt4_state.json"
	}
	return "quantpulse_mt5_state.json"
}

func mtCmdFilename(mtVer string) string {
	if strings.EqualFold(mtVer, "mt4") {
		return "quantpulse_mt4_cmd.json"
	}
	return "quantpulse_mt5_cmd.txt"
}

func mtReplyFilename(mtVer string) string {
	if strings.EqualFold(mtVer, "mt4") {
		return "quantpulse_mt4_reply.json"
	}
	return "quantpulse_mt5_reply.json"
}

type mtFileState struct {
	BrokerID      string  `json:"brokerId"`
	Currency      string  `json:"currency"`
	Cash          float64 `json:"cash"`
	Equity        float64 `json:"equity"`
	BuyingPower   float64 `json:"buyingPower"`
	UnrealizedPnL float64 `json:"unrealizedPnl"`
	Positions     []struct {
		Symbol        string  `json:"symbol"`
		Quantity      float64 `json:"quantity"`
		AvgCost       float64 `json:"avgCost"`
		CurrentPrice  float64 `json:"currentPrice"`
		UnrealizedPnL float64 `json:"unrealizedPnl"`
		StopLoss      float64 `json:"stopLoss,omitempty"`
		TakeProfit    float64 `json:"takeProfit,omitempty"`
	} `json:"positions"`
}

// ReadMTStateFromFile reads real-time account & position snapshot directly from MetaQuotes Common/Files (zero Python).
func ReadMTStateFromFile(mtVer, commonDir string) (types.AccountSnapshot, []types.Position, error) {
	if commonDir == "" {
		dir, ok := FindActiveMTCommonDir(mtVer, "")
		if !ok {
			return types.AccountSnapshot{}, nil, fmt.Errorf("未检测到 %s", mtStateFilename(mtVer))
		}
		commonDir = dir
	}
	fpath := filepath.Join(commonDir, mtStateFilename(mtVer))
	raw, err := os.ReadFile(fpath)
	if err != nil {
		return types.AccountSnapshot{}, nil, err
	}
	var st mtFileState
	if err := json.Unmarshal(raw, &st); err != nil {
		return types.AccountSnapshot{}, nil, fmt.Errorf("解析 %s 失败: %w", mtStateFilename(mtVer), err)
	}
	if st.Currency == "" {
		st.Currency = "USD"
	}
	if st.Equity == 0 && st.Cash > 0 {
		st.Equity = st.Cash
	}
	peak := st.Cash
	if st.Equity > peak {
		peak = st.Equity
	}
	acct := types.AccountSnapshot{
		BrokerID:      strings.ToLower(mtVer),
		BrokerName:    strings.ToUpper(mtVer) + " [原生直连 · 免Python]",
		Mode:          "bridge",
		Currency:      st.Currency,
		InitialEquity: st.Cash,
		Cash:          st.Cash,
		Equity:        st.Equity,
		BuyingPower:   st.BuyingPower,
		UnrealizedPnL: st.UnrealizedPnL,
		PeakEquity:    peak,
		UpdatedAt:     time.Now().UTC().Unix(),
	}
	positions := make([]types.Position, 0, len(st.Positions))
	for _, p := range st.Positions {
		avail := p.Quantity
		if avail < 0 {
			avail = -avail
		}
		canonSym := CanonicalFXSymbol(p.Symbol)
		if canonSym == "" {
			canonSym = p.Symbol
		}
		dispName := p.Symbol
		if strings.EqualFold(dispName, canonSym) {
			dispName = ""
		}
		positions = append(positions, types.Position{
			BrokerID:      strings.ToLower(mtVer),
			Symbol:        canonSym,
			DisplayName:   dispName,
			Market:        types.MarketForex,
			Quantity:      p.Quantity,
			AvailableQty:  avail,
			AvgCost:       p.AvgCost,
			CurrentPrice:  p.CurrentPrice,
			MarketValue:   avail * p.CurrentPrice,
			UnrealizedPnL: p.UnrealizedPnL,
			StopLoss:      p.StopLoss,
			TakeProfit:    p.TakeProfit,
		})
	}
	return acct, positions, nil
}

func dispatchMTFileCommand(ctx context.Context, mtVer, commonDir, line string) ([]byte, error) {
	if commonDir == "" {
		dir, ok := FindActiveMTCommonDir(mtVer, "")
		if !ok {
			return nil, fmt.Errorf("%s 原生通道未就绪，请先挂载内置 EA 到图表并开启自动交易", strings.ToUpper(mtVer))
		}
		commonDir = dir
	}

	mtFileMu.Lock()
	defer mtFileMu.Unlock()

	cmdPath := filepath.Join(commonDir, mtCmdFilename(mtVer))
	replyPath := filepath.Join(commonDir, mtReplyFilename(mtVer))
	_ = os.Remove(replyPath)

	tmpPath := cmdPath + ".tmp"
	if err := os.WriteFile(tmpPath, []byte(line), 0o644); err != nil {
		return nil, fmt.Errorf("写入 %s 指令失败: %w", strings.ToUpper(mtVer), err)
	}
	if err := os.Rename(tmpPath, cmdPath); err != nil {
		return nil, fmt.Errorf("提交 %s 指令失败: %w", strings.ToUpper(mtVer), err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		if raw, err := os.ReadFile(replyPath); err == nil && len(raw) > 0 {
			_ = os.Remove(replyPath)
			return raw, nil
		}
		time.Sleep(60 * time.Millisecond)
	}
	return nil, fmt.Errorf("等待 %s EA 回执超时（5秒），请确认图表右上角笑脸/绿色算法交易已亮起", strings.ToUpper(mtVer))
}

// PlaceMTOrderViaFile dispatches an order (or Hedging-safe CLOSE when ReduceOnly=true) directly through MetaQuotes Common/Files IPC.
func PlaceMTOrderViaFile(ctx context.Context, mtVer, commonDir string, req types.OrderRequest) (types.Order, error) {
	action := strings.ToUpper(string(req.Side))
	if req.ReduceOnly {
		action = "CLOSE"
	}
	lots := float64(int64(req.Quantity*100.0+1e-9)) / 100.0
	if lots < 0.01 {
		return types.Order{}, fmt.Errorf("%s 最小下单手数为 0.01 手（当前 %.4f）", strings.ToUpper(mtVer), req.Quantity)
	}
	line := fmt.Sprintf("%s|%s|%.2f|%.5f|%.5f", action, req.Symbol, lots, req.StopLoss, req.TakeProfit)
	raw, err := dispatchMTFileCommand(ctx, mtVer, commonDir, line)
	if err != nil {
		return types.Order{}, err
	}
	var rep struct {
		OK           bool    `json:"ok"`
		ID           string  `json:"id"`
		Symbol       string  `json:"symbol"`
		AvgFillPrice float64 `json:"avgFillPrice"`
		Error        string  `json:"error"`
	}
	if jerr := json.Unmarshal(raw, &rep); jerr != nil {
		return types.Order{}, fmt.Errorf("解析 %s 回执失败: %w", strings.ToUpper(mtVer), jerr)
	}
	if !rep.OK {
		return types.Order{}, fmt.Errorf("%s EA 拒单: %s", strings.ToUpper(mtVer), rep.Error)
	}
	now := time.Now().UTC().Unix()
	sym := req.Symbol
	if rep.Symbol != "" {
		if canon := CanonicalFXSymbol(rep.Symbol); canon != "" {
			sym = canon
		} else {
			sym = rep.Symbol
		}
	}
	ordID := rep.ID
	if ordID == "" {
		ordID = fmt.Sprintf("%s-%d", strings.ToUpper(mtVer), time.Now().UnixNano())
	}
	return types.Order{
		ID:            ordID,
		ClientOrderID: req.ClientOrderID,
		BrokerID:      strings.ToLower(mtVer),
		Symbol:        sym,
		Market:        req.Market,
		Side:          req.Side,
		Type:          req.Type,
		Quantity:      req.Quantity,
		FilledQty:     req.Quantity,
		Price:         rep.AvgFillPrice,
		AvgFillPrice:  rep.AvgFillPrice,
		StopLoss:      req.StopLoss,
		TakeProfit:    req.TakeProfit,
		Status:        types.OrderFilled,
		StrategyID:    req.StrategyID,
		BotID:         req.BotID,
		Reason:        req.Reason,
		CreatedAt:     now,
		UpdatedAt:     now,
	}, nil
}

// CancelMTOrderViaFile cancels a pending MT4/MT5 order directly via Common/Files IPC (zero Python).
func CancelMTOrderViaFile(ctx context.Context, mtVer, commonDir, orderID string) error {
	line := fmt.Sprintf("CANCEL|%s|0|0|0", strings.TrimSpace(orderID))
	raw, err := dispatchMTFileCommand(ctx, mtVer, commonDir, line)
	if err != nil {
		return err
	}
	var rep struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if jerr := json.Unmarshal(raw, &rep); jerr != nil {
		return fmt.Errorf("解析 %s 撤单回执失败: %w", strings.ToUpper(mtVer), jerr)
	}
	if !rep.OK {
		return fmt.Errorf("%s EA 撤单失败: %s", strings.ToUpper(mtVer), rep.Error)
	}
	return nil
}
