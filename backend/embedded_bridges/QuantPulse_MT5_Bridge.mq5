//+------------------------------------------------------------------+
//|                                       QuantPulse_MT5_Bridge.mq5  |
//|                       QuantPulse (脉动量化) Official MT5 Bridge EA |
//|                                     https://github.com/ZhifuXue  |
//+------------------------------------------------------------------+
#property copyright "QuantPulse Open Source (MIT)"
#property version   "1.50"
#include <Trade\Trade.mqh>

CTrade trade;
input ulong  MagicNumber     = 202615;
input int    MaxDeviation    = 25;
input string BridgeCmdFile   = "quantpulse_mt5_cmd.txt";
input string BridgeOutFile   = "quantpulse_mt5_reply.json";
input string BridgeStateFile = "quantpulse_mt5_state.json";

// Auto-resolve broker symbol suffixes such as XAUUSD -> XAUUSDm / XAUUSD.pro / GOLD, NAS100 -> USTEC
string ResolveBrokerSymbol(string reqSym)
{
   MqlTick tick;
   if(SymbolSelect(reqSym, true) && SymbolInfoTick(reqSym, tick) && tick.bid > 0)
      return reqSym;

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

         if(matched && SymbolSelect(cand, true) && SymbolInfoTick(cand, tick) && tick.bid > 0)
            return cand;
      }
   }
   return reqSym;
}

// Align lot size to broker SYMBOL_VOLUME_MIN / MAX / STEP to prevent retcode=10014 Invalid Volume
double NormalizeVolume(string sym, double vol)
{
   double minVol  = SymbolInfoDouble(sym, SYMBOL_VOLUME_MIN);
   double maxVol  = SymbolInfoDouble(sym, SYMBOL_VOLUME_MAX);
   double stepVol = SymbolInfoDouble(sym, SYMBOL_VOLUME_STEP);
   if(stepVol <= 0.0) stepVol = 0.01;
   if(minVol  <= 0.0) minVol  = stepVol;
   if(maxVol  <= 0.0) maxVol  = 100.0;

   double snapped = MathFloor((vol / stepVol) + 1e-8) * stepVol;
   if(snapped < minVol) snapped = minVol;
   if(snapped > maxVol) snapped = maxVol;
   int digits = (stepVol >= 1.0) ? 0 : (stepVol >= 0.1 ? 1 : 2);
   return NormalizeDouble(snapped, digits);
}

void WriteReply(string payload)
{
   int rh = FileOpen(BridgeOutFile, FILE_WRITE|FILE_TXT|FILE_ANSI|FILE_COMMON);
   if(rh != INVALID_HANDLE)
   {
      FileWriteString(rh, payload);
      FileClose(rh);
   }
}

void WriteAccountState()
{
   int h = FileOpen(BridgeStateFile, FILE_WRITE|FILE_TXT|FILE_ANSI|FILE_COMMON);
   if(h == INVALID_HANDLE) return;

   bool termConn = (TerminalInfoInteger(TERMINAL_CONNECTED) != 0);
   long loginId  = AccountInfoInteger(ACCOUNT_LOGIN);
   string json = "{";
   json += "\"brokerId\":\"mt5\",\"currency\":\"" + AccountInfoString(ACCOUNT_CURRENCY) + "\",";
   json += "\"login\":" + IntegerToString(loginId) + ",";
   json += "\"connected\":" + (termConn ? "true" : "false") + ",";
   json += "\"updatedAt\":" + IntegerToString((long)TimeGMT()) + ",";
   json += "\"cash\":" + DoubleToString(AccountInfoDouble(ACCOUNT_BALANCE), 2) + ",";
   json += "\"equity\":" + DoubleToString(AccountInfoDouble(ACCOUNT_EQUITY), 2) + ",";
   json += "\"buyingPower\":" + DoubleToString(AccountInfoDouble(ACCOUNT_MARGIN_FREE), 2) + ",";
   json += "\"unrealizedPnl\":" + DoubleToString(AccountInfoDouble(ACCOUNT_PROFIT), 2) + ",";
   json += "\"positions\":[";

   bool first = true;
   int total = PositionsTotal();
   for(int i = 0; i < total; i++)
   {
      ulong ticket = PositionGetTicket(i);
      if(ticket == 0) continue;
      if(!PositionSelectByTicket(ticket)) continue;
      long ptype = PositionGetInteger(POSITION_TYPE);
      double vol = PositionGetDouble(POSITION_VOLUME);
      double qty = (ptype == POSITION_TYPE_BUY) ? vol : -vol;
      if(!first) json += ",";
      first = false;
      json += "{\"symbol\":\"" + PositionGetString(POSITION_SYMBOL) + "\",\"quantity\":" + DoubleToString(qty, 2) +
              ",\"avgCost\":" + DoubleToString(PositionGetDouble(POSITION_PRICE_OPEN), 5) +
              ",\"currentPrice\":" + DoubleToString(PositionGetDouble(POSITION_PRICE_CURRENT), 5) +
              ",\"unrealizedPnl\":" + DoubleToString(PositionGetDouble(POSITION_PROFIT), 2) +
              ",\"stopLoss\":" + DoubleToString(PositionGetDouble(POSITION_SL), 5) +
              ",\"takeProfit\":" + DoubleToString(PositionGetDouble(POSITION_TP), 5) +
              ",\"ticket\":" + IntegerToString((long)ticket) + "}";
   }
   json += "]}";
   FileWriteString(h, json);
   FileClose(h);
}

int OnInit()
{
   trade.SetExpertMagicNumber(MagicNumber);
   trade.SetDeviationInPoints(MaxDeviation);
   EventSetMillisecondTimer(200);
   WriteAccountState();
   Print("[QuantPulse MT5 Bridge v1.54] Ready (Auto Filling Mode + Hedging Close + Modify/Cancel + Native IPC).");
   return(INIT_SUCCEEDED);
}

void OnDeinit(const int reason)
{
   EventKillTimer();
   FileDelete(BridgeStateFile, FILE_COMMON);
}

void OnTick()
{
   WriteAccountState();
}

void OnTimer()
{
   WriteAccountState();
   if(!FileIsExist(BridgeCmdFile, FILE_COMMON)) return;
   int h = FileOpen(BridgeCmdFile, FILE_READ|FILE_TXT|FILE_ANSI|FILE_COMMON);
   if(h == INVALID_HANDLE) return;
   string line = FileReadString(h);
   FileClose(h);
   FileDelete(BridgeCmdFile, FILE_COMMON);

   string parts[];
   int n = StringSplit(line, '|', parts);
   if(n < 2) return;

   string action = parts[0];
   StringToUpper(action);

   // 1. CANCEL|<orderTicket>
   if(action == "CANCEL")
   {
      ulong ticket = (ulong)StringToInteger(parts[1]);
      bool ok = trade.OrderDelete(ticket);
      if(ok)
         WriteReply(StringFormat("{\"ok\":true,\"id\":\"%I64u\"}", ticket));
      else
         WriteReply(StringFormat("{\"ok\":false,\"error\":\"retcode=%u %s\"}", trade.ResultRetcode(), trade.ResultRetcodeDescription()));
      return;
   }

   if(n < 3) return;
   string sym  = ResolveBrokerSymbol(parts[1]);
   double reqV = StringToDouble(parts[2]);
   double sl   = (n > 3) ? StringToDouble(parts[3]) : 0.0;
   double tp   = (n > 4) ? StringToDouble(parts[4]) : 0.0;
   double symMaxVol = SymbolInfoDouble(sym, SYMBOL_VOLUME_MAX);
   if(symMaxVol > 0.0 && action != "CLOSE" && action != "MODIFY" && reqV > symMaxVol + 1e-8)
   {
      WriteReply(StringFormat("{\"ok\":false,\"error\":\"Requested volume %.2f exceeds symbol max %.2f\"}", reqV, symMaxVol));
      return;
   }

   // Auto-detect broker's supported filling policy (FOK / IOC / RETURN) — eliminates retcode=10030!
   trade.SetTypeFillingBySymbol(sym);

   // 2. CLOSE|<symbol>|<lots> (proper ticket-level close for Hedging & Netting accounts!)
   if(action == "CLOSE")
   {
      double remaining = reqV;
      bool closeAll = (remaining <= 0.0);
      int closedCount = 0;
      double lastPx = 0.0;
      ulong lastOrder = 0;
      for(int i = PositionsTotal() - 1; i >= 0; i--)
      {
         ulong ticket = PositionGetTicket(i);
         if(ticket == 0 || !PositionSelectByTicket(ticket)) continue;
         if(PositionGetString(POSITION_SYMBOL) != sym) continue;
         double posVol = PositionGetDouble(POSITION_VOLUME);
         bool ok = false;
         if(closeAll || remaining >= posVol - 1e-6)
         {
            ok = trade.PositionClose(ticket, MaxDeviation);
            if(ok) remaining -= posVol;
         }
         else if(remaining > 0.0)
         {
            double partVol = NormalizeVolume(sym, remaining);
            ok = trade.PositionClosePartial(ticket, partVol, MaxDeviation);
            if(ok) remaining = 0.0;
         }
         if(ok)
         {
            closedCount++;
            lastPx = trade.ResultPrice();
            lastOrder = trade.ResultOrder();
         }
         if(!closeAll && remaining <= 1e-6) break;
      }
      if(closedCount > 0)
         WriteReply(StringFormat("{\"ok\":true,\"id\":\"%I64u\",\"symbol\":\"%s\",\"avgFillPrice\":%.5f}", lastOrder, sym, lastPx));
      else
         WriteReply(StringFormat("{\"ok\":false,\"error\":\"no matching open position to close for %s (retcode=%u)\"}", sym, trade.ResultRetcode()));
      return;
   }

   // 3. MODIFY|<symbol>|0|<sl>|<tp>
   if(action == "MODIFY")
   {
      int modCount = 0;
      for(int i = PositionsTotal() - 1; i >= 0; i--)
      {
         ulong ticket = PositionGetTicket(i);
         if(ticket == 0 || !PositionSelectByTicket(ticket)) continue;
         if(PositionGetString(POSITION_SYMBOL) != sym) continue;
         double newSL = (sl > 0.0) ? sl : PositionGetDouble(POSITION_SL);
         double newTP = (tp > 0.0) ? tp : PositionGetDouble(POSITION_TP);
         if(trade.PositionModify(ticket, newSL, newTP))
            modCount++;
      }
      if(modCount > 0)
         WriteReply(StringFormat("{\"ok\":true,\"symbol\":\"%s\"}", sym));
      else
         WriteReply(StringFormat("{\"ok\":false,\"error\":\"position modify failed for %s (retcode=%u)\"}", sym, trade.ResultRetcode()));
      return;
   }

   // 4. BUY / SELL market execution with broker-normalized lot step & filling policy
   double vol = NormalizeVolume(sym, reqV);
   bool ok = false;
   if(action == "BUY")
      ok = trade.Buy(vol, sym, 0.0, sl, tp, "QuantPulse MT5");
   else
      ok = trade.Sell(vol, sym, 0.0, sl, tp, "QuantPulse MT5");

   if(ok)
      WriteReply(StringFormat("{\"ok\":true,\"id\":\"%I64u\",\"symbol\":\"%s\",\"avgFillPrice\":%.5f}", trade.ResultOrder(), sym, trade.ResultPrice()));
   else
      WriteReply(StringFormat("{\"ok\":false,\"error\":\"retcode=%u %s (%s)\"}", trade.ResultRetcode(), trade.ResultRetcodeDescription(), sym));
}
