//+------------------------------------------------------------------+
//|                                       QuantPulse_MT5_Bridge.mq5  |
//|                       QuantPulse (脉动量化) Official MT5 Bridge EA |
//|                                     https://github.com/ZhifuXue  |
//+------------------------------------------------------------------+
#property copyright "QuantPulse Open Source (MIT)"
#property version   "1.00"
#include <Trade\Trade.mqh>

CTrade trade;
input ulong  MagicNumber    = 202615;
input int    MaxDeviation   = 25;
input string BridgeCmdFile  = "quantpulse_mt5_cmd.txt";
input string BridgeOutFile  = "quantpulse_mt5_reply.json";

int OnInit()
{
   trade.SetExpertMagicNumber(MagicNumber);
   trade.SetDeviationInPoints(MaxDeviation);
   EventSetMillisecondTimer(200);
   Print("[QuantPulse MT5 Bridge] Ready. Recommended: pair with quantpulse_mt5_bridge.py for direct HTTP/JSON execution.");
   return(INIT_SUCCEEDED);
}

void OnDeinit(const int reason)
{
   EventKillTimer();
}

void OnTimer()
{
   if(!FileIsExist(BridgeCmdFile, FILE_COMMON)) return;
   int h = FileOpen(BridgeCmdFile, FILE_READ|FILE_TXT|FILE_ANSI|FILE_COMMON);
   if(h == INVALID_HANDLE) return;
   string line = FileReadString(h);
   FileClose(h);
   FileDelete(BridgeCmdFile, FILE_COMMON);

   string parts[];
   if(StringSplit(line, '|', parts) < 3) return;
   string side = parts[0];
   string sym  = parts[1];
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
         FileWriteString(rh, StringFormat("{\"ok\":true,\"id\":\"%I64u\",\"avgFillPrice\":%.5f}", trade.ResultOrder(), trade.ResultPrice()));
      else
         FileWriteString(rh, StringFormat("{\"ok\":false,\"error\":\"retcode=%u %s\"}", trade.ResultRetcode(), trade.ResultRetcodeDescription()));
      FileClose(rh);
   }
}
