//+------------------------------------------------------------------+
//|                                       QuantPulse_MT5_Bridge.mq5  |
//|                       QuantPulse (脉动量化) Official MT5 Bridge EA |
//|                                     https://github.com/ZhifuXue  |
//+------------------------------------------------------------------+
#property copyright "QuantPulse Open Source (MIT)"
#property version   "1.10"
#include <Trade\Trade.mqh>

CTrade trade;
input ulong  MagicNumber     = 202615;
input int    MaxDeviation    = 25;
input string BridgeCmdFile   = "quantpulse_mt5_cmd.txt";
input string BridgeOutFile   = "quantpulse_mt5_reply.json";
input string BridgeStateFile = "quantpulse_mt5_state.json";

// Auto-resolve broker symbol suffixes such as XAUUSD -> XAUUSDm / XAUUSD.pro / GOLD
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
         if(upperCand == upperReq || StringFind(upperCand, upperReq) == 0 ||
            (upperReq == "XAUUSD" && (StringFind(upperCand, "GOLD") == 0 || StringFind(upperCand, "XAUUSD") == 0)))
         {
            if(SymbolSelect(cand, true) && SymbolInfoTick(cand, tick) && tick.bid > 0)
               return cand;
         }
      }
   }
   return reqSym;
}

void WriteAccountState()
{
   int h = FileOpen(BridgeStateFile, FILE_WRITE|FILE_TXT|FILE_ANSI|FILE_COMMON);
   if(h == INVALID_HANDLE) return;

   string json = "{";
   json += "\"brokerId\":\"mt5\",\"currency\":\"" + AccountInfoString(ACCOUNT_CURRENCY) + "\",";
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
   Print("[QuantPulse MT5 Bridge] Ready (Native Go zero-Python Common/Files IPC enabled).");
   return(INIT_SUCCEEDED);
}

void OnDeinit(const int reason)
{
   EventKillTimer();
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
   if(StringSplit(line, '|', parts) < 3) return;
   string side = parts[0];
   string sym  = ResolveBrokerSymbol(parts[1]);
   double vol  = NormalizeDouble(StringToDouble(parts[2]), 2);
   double sl   = (ArraySize(parts) > 3) ? StringToDouble(parts[3]) : 0.0;
   double tp   = (ArraySize(parts) > 4) ? StringToDouble(parts[4]) : 0.0;

   bool ok = false;
   if(side == "BUY")
      ok = trade.Buy(vol, sym, 0.0, sl, tp, "QuantPulse MT5");
   else
      ok = trade.Sell(vol, sym, 0.0, sl, tp, "QuantPulse MT5");

   int rh = FileOpen(BridgeOutFile, FILE_WRITE|FILE_TXT|FILE_ANSI|FILE_COMMON);
   if(rh != INVALID_HANDLE)
   {
      if(ok)
         FileWriteString(rh, StringFormat("{\"ok\":true,\"id\":\"%I64u\",\"symbol\":\"%s\",\"avgFillPrice\":%.5f}", trade.ResultOrder(), sym, trade.ResultPrice()));
      else
         FileWriteString(rh, StringFormat("{\"ok\":false,\"error\":\"retcode=%u %s (%s)\"}", trade.ResultRetcode(), trade.ResultRetcodeDescription(), sym));
      FileClose(rh);
   }
}
