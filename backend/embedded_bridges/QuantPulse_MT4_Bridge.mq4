//+------------------------------------------------------------------+
//|                                       QuantPulse_MT4_Bridge.mq4  |
//|                       QuantPulse (脉动量化) Official MT4 Bridge EA |
//|                                     https://github.com/ZhifuXue  |
//+------------------------------------------------------------------+
#property copyright "QuantPulse Open Source (MIT)"
#property version   "1.50"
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
         bool matched = (upperCand == upperReq || StringFind(upperCand, upperReq) == 0);
         if(!matched && upperReq == "XAUUSD")
            matched = (StringFind(upperCand, "GOLD") == 0 || StringFind(upperCand, "XAUUSD") == 0);
         else if(!matched && upperReq == "XAGUSD")
            matched = (StringFind(upperCand, "SILVER") == 0 || StringFind(upperCand, "XAGUSD") == 0);
         else if(!matched && upperReq == "USOIL")
            matched = (StringFind(upperCand, "WTI") == 0 || StringFind(upperCand, "XTIUSD") == 0 || StringFind(upperCand, "USOIL") == 0);
         else if(!matched && upperReq == "NAS100")
            matched = (StringFind(upperCand, "USTEC") == 0 || StringFind(upperCand, "US100") == 0 || StringFind(upperCand, "NDX") == 0);
         else if(!matched && upperReq == "US30")
            matched = (StringFind(upperCand, "DJ30") == 0 || StringFind(upperCand, "WS30") == 0);

         if(matched)
         {
            SymbolSelect(cand, true);
            if(MarketInfo(cand, MODE_BID) > 0) return cand;
         }
      }
   }
   return reqSym;
}

double NormalizeLots(string sym, double lots)
{
   double minLot  = MarketInfo(sym, MODE_MINLOT);
   double maxLot  = MarketInfo(sym, MODE_MAXLOT);
   double stepLot = MarketInfo(sym, MODE_LOTSTEP);
   if(stepLot <= 0.0) stepLot = 0.01;
   if(minLot  <= 0.0) minLot  = stepLot;
   if(maxLot  <= 0.0) maxLot  = 100.0;

   double snapped = MathFloor((lots / stepLot) + 1e-8) * stepLot;
   if(snapped < minLot) snapped = minLot;
   if(snapped > maxLot) snapped = maxLot;
   int digits = (stepLot >= 1.0) ? 0 : (stepLot >= 0.1 ? 1 : 2);
   return NormalizeDouble(snapped, digits);
}

void WriteReply(string payload)
{
   int rh = FileOpen(BridgeReplyFile, FILE_WRITE|FILE_TXT|FILE_ANSI|FILE_COMMON);
   if(rh != INVALID_HANDLE)
   {
      FileWriteString(rh, payload);
      FileClose(rh);
   }
}

int OnInit()
{
   EventSetMillisecondTimer(TimerMs);
   Print("[QuantPulse MT4 Bridge v1.50] Initialized (Magic=", MagicNumber, ", Hedging Close + Cancel + Modify ready).");
   WriteAccountState();
   return(INIT_SUCCEEDED);
}

void OnDeinit(const int reason)
{
   EventKillTimer();
   FileDelete(BridgeStateFile, FILE_COMMON);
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
   json += "\"login\":" + IntegerToString(AccountNumber()) + ",";
   json += "\"connected\":" + (IsConnected() ? "true" : "false") + ",";
   json += "\"updatedAt\":" + IntegerToString((int)TimeGMT()) + ",";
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
              ",\"stopLoss\":" + DoubleToString(OrderStopLoss(), 5) +
              ",\"takeProfit\":" + DoubleToString(OrderTakeProfit(), 5) +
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

   // Protocol:
   //   BUY|XAUUSD|0.10|SL|TP
   //   SELL|EURUSD|0.20|SL|TP
   //   CLOSE|XAUUSD|0.10|0|0
   //   CANCEL|<ticket>
   //   MODIFY|XAUUSD|0|SL|TP
   string parts[];
   int n = StringSplit(cmd, '|', parts);
   if(n < 2) return;

   string action = parts[0];
   StringToUpper(action);

   if(action == "CANCEL")
   {
      int ticket = (int)StrToInteger(parts[1]);
      if(OrderDelete(ticket))
         WriteReply("{\"ok\":true,\"id\":\"" + IntegerToString(ticket) + "\"}");
      else
         WriteReply("{\"ok\":false,\"error\":\"MT4 OrderDelete failed err=" + IntegerToString(GetLastError()) + "\"}");
      return;
   }

   if(n < 3) return;
   string sym  = ResolveBrokerSymbol(parts[1]);
   double reqL = StrToDouble(parts[2]);
   double sl   = (n > 3) ? StrToDouble(parts[3]) : 0.0;
   double tp   = (n > 4) ? StrToDouble(parts[4]) : 0.0;
   double symMaxLot = MarketInfo(sym, MODE_MAXLOT);
   if(symMaxLot > 0.0 && action != "CLOSE" && action != "MODIFY" && reqL > symMaxLot + 1e-8)
   {
      WriteReply("{\"ok\":false,\"error\":\"Requested lots exceed symbol maxLot\"}");
      return;
   }

   if(action == "CLOSE")
   {
      double remaining = reqL;
      bool closeAll = (remaining <= 0.0);
      int closedCount = 0;
      double lastPx = 0.0;
      int lastTicket = 0;
      for(int i = OrdersTotal() - 1; i >= 0; i--)
      {
         if(!OrderSelect(i, SELECT_BY_POS, MODE_TRADES)) continue;
         if(OrderSymbol() != sym) continue;
         if(OrderType() != OP_BUY && OrderType() != OP_SELL) continue;
         double oLots = OrderLots();
         double closeLots = closeAll ? oLots : MathMin(oLots, remaining);
         closeLots = NormalizeLots(sym, closeLots);
         double closePx = (OrderType() == OP_BUY) ? MarketInfo(sym, MODE_BID) : MarketInfo(sym, MODE_ASK);
         if(OrderClose(OrderTicket(), closeLots, closePx, MaxSlippagePts, clrOrange))
         {
            closedCount++;
            lastPx = closePx;
            lastTicket = OrderTicket();
            remaining -= closeLots;
         }
         if(!closeAll && remaining <= 1e-6) break;
      }
      if(closedCount > 0)
         WriteReply("{\"ok\":true,\"id\":\"" + IntegerToString(lastTicket) + "\",\"symbol\":\"" + sym + "\",\"avgFillPrice\":" + DoubleToString(lastPx, 5) + "}");
      else
         WriteReply("{\"ok\":false,\"error\":\"MT4 OrderClose failed (" + sym + ") err=" + IntegerToString(GetLastError()) + "\"}");
      return;
   }

   if(action == "MODIFY")
   {
      int modCount = 0;
      for(int i = OrdersTotal() - 1; i >= 0; i--)
      {
         if(!OrderSelect(i, SELECT_BY_POS, MODE_TRADES)) continue;
         if(OrderSymbol() != sym) continue;
         if(OrderType() != OP_BUY && OrderType() != OP_SELL) continue;
         double newSL = (sl > 0.0) ? sl : OrderStopLoss();
         double newTP = (tp > 0.0) ? tp : OrderTakeProfit();
         if(OrderModify(OrderTicket(), OrderOpenPrice(), newSL, newTP, 0, clrGold))
            modCount++;
      }
      if(modCount > 0)
         WriteReply("{\"ok\":true,\"symbol\":\"" + sym + "\"}");
      else
         WriteReply("{\"ok\":false,\"error\":\"MT4 OrderModify failed (" + sym + ") err=" + IntegerToString(GetLastError()) + "\"}");
      return;
   }

   double lots = NormalizeLots(sym, reqL);
   int op = (action == "BUY") ? OP_BUY : OP_SELL;
   double px = (op == OP_BUY) ? MarketInfo(sym, MODE_ASK) : MarketInfo(sym, MODE_BID);
   int ticket = OrderSend(sym, op, lots, px, MaxSlippagePts, sl, tp, "QuantPulse Autopilot", MagicNumber, 0, clrDodgerBlue);

   if(ticket > 0)
      WriteReply("{\"ok\":true,\"id\":\"" + IntegerToString(ticket) + "\",\"symbol\":\"" + sym + "\",\"avgFillPrice\":" + DoubleToString(px, 5) + "}");
   else
      WriteReply("{\"ok\":false,\"error\":\"MT4 OrderSend failed (" + sym + ") err=" + IntegerToString(GetLastError()) + "\"}");
}
