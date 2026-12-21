//+------------------------------------------------------------------+
//|                                       QuantPulse_MT4_Bridge.mq4  |
//|                       QuantPulse (脉动量化) Official MT4 Bridge EA |
//|                                     https://github.com/ZhifuXue  |
//+------------------------------------------------------------------+
#property copyright "QuantPulse Open Source (MIT)"
#property version   "1.10"
#property strict

input string BridgePollFile   = "quantpulse_mt4_cmd.json";
input string BridgeReplyFile  = "quantpulse_mt4_reply.json";
input string BridgeStateFile  = "quantpulse_mt4_state.json";
input int    MagicNumber      = 202612;
input int    MaxSlippagePts   = 25;
input int    TimerMs          = 250;

// Auto-resolve broker symbol suffixes such as XAUUSD -> XAUUSDm / XAUUSD.pro / GOLD
string ResolveBrokerSymbol(string reqSym)
{
   if(MarketInfo(reqSym, MODE_BID) > 0) return reqSym;
   string upperReq = reqSym;
   StringToUpper(upperReq);

   for(int pass = 0; pass < 2; pass++)
   {
      bool selectedOnly = (pass == 0);
      int total = SymbolsTotal(selectedOnly);
      for(int i = 0; i < total; i++)
      {
         string cand = SymbolName(i, selectedOnly);
         string upperCand = cand;
         StringToUpper(upperCand);
         if(upperCand == upperReq || StringFind(upperCand, upperReq) == 0 ||
            (upperReq == "XAUUSD" && (StringFind(upperCand, "GOLD") == 0 || StringFind(upperCand, "XAUUSD") == 0)))
         {
            SymbolSelect(cand, true);
            if(MarketInfo(cand, MODE_BID) > 0) return cand;
         }
      }
   }
   return reqSym;
}

int OnInit()
{
   EventSetMillisecondTimer(TimerMs);
   Print("[QuantPulse MT4 Bridge] Initialized (Magic=", MagicNumber, "). Native Go & HTTP bridge ready...");
   WriteAccountState();
   return(INIT_SUCCEEDED);
}

void OnDeinit(const int reason)
{
   EventKillTimer();
   Print("[QuantPulse MT4 Bridge] Stopped.");
}

void OnTick()
{
   WriteAccountState();
}

void OnTimer()
{
   WriteAccountState();
   ProcessPendingCommand();
}

void WriteAccountState()
{
   int h = FileOpen(BridgeStateFile, FILE_WRITE|FILE_TXT|FILE_ANSI|FILE_COMMON);
   if(h == INVALID_HANDLE) return;

   string json = "{";
   json += "\"brokerId\":\"mt4\",\"currency\":\"" + AccountCurrency() + "\",";
   json += "\"cash\":" + DoubleToString(AccountBalance(), 2) + ",";
   json += "\"equity\":" + DoubleToString(AccountEquity(), 2) + ",";
   json += "\"buyingPower\":" + DoubleToString(AccountFreeMargin(), 2) + ",";
   json += "\"unrealizedPnl\":" + DoubleToString(AccountProfit(), 2) + ",";
   json += "\"positions\":[";

   bool first = true;
   for(int i = OrdersTotal() - 1; i >= 0; i--)
   {
      if(!OrderSelect(i, SELECT_BY_POS, MODE_TRADES)) continue;
      if(OrderType() != OP_BUY && OrderType() != OP_SELL) continue;
      if(!first) json += ",";
      first = false;
      double qty = (OrderType() == OP_BUY) ? OrderLots() : -OrderLots();
      json += "{\"symbol\":\"" + OrderSymbol() + "\",\"quantity\":" + DoubleToString(qty, 2) +
              ",\"avgCost\":" + DoubleToString(OrderOpenPrice(), 5) +
              ",\"currentPrice\":" + DoubleToString(OrderClosePrice(), 5) +
              ",\"unrealizedPnl\":" + DoubleToString(OrderProfit(), 2) +
              ",\"ticket\":" + IntegerToString(OrderTicket()) + "}";
   }
   json += "]}";
   FileWriteString(h, json);
   FileClose(h);
}

void ProcessPendingCommand()
{
   if(!FileIsExist(BridgePollFile, FILE_COMMON)) return;
   int h = FileOpen(BridgePollFile, FILE_READ|FILE_TXT|FILE_ANSI|FILE_COMMON);
   if(h == INVALID_HANDLE) return;
   string cmd = FileReadString(h, 4096);
   FileClose(h);
   FileDelete(BridgePollFile, FILE_COMMON);

   // Simple format: BUY|XAUUSD|0.10|0|0  or SELL|EURUSD|0.20|SL|TP
   string parts[];
   int n = StringSplit(cmd, '|', parts);
   if(n < 3) return;

   string side = parts[0];
   string sym  = ResolveBrokerSymbol(parts[1]);
   double lots = NormalizeDouble(StrToDouble(parts[2]), 2);
   double sl   = (n > 3) ? StrToDouble(parts[3]) : 0.0;
   double tp   = (n > 4) ? StrToDouble(parts[4]) : 0.0;

   int op = (side == "BUY") ? OP_BUY : OP_SELL;
   double px = (op == OP_BUY) ? MarketInfo(sym, MODE_ASK) : MarketInfo(sym, MODE_BID);
   int ticket = OrderSend(sym, op, lots, px, MaxSlippagePts, sl, tp, "QuantPulse Autopilot", MagicNumber, 0, clrDodgerBlue);

   int rh = FileOpen(BridgeReplyFile, FILE_WRITE|FILE_TXT|FILE_ANSI|FILE_COMMON);
   if(rh != INVALID_HANDLE)
   {
      if(ticket > 0)
         FileWriteString(rh, "{\"ok\":true,\"id\":\"" + IntegerToString(ticket) + "\",\"symbol\":\"" + sym + "\",\"avgFillPrice\":" + DoubleToString(px, 5) + "}");
      else
         FileWriteString(rh, "{\"ok\":false,\"error\":\"MT4 OrderSend failed (" + sym + ") err=" + IntegerToString(GetLastError()) + "\"}");
      FileClose(rh);
   }
}
