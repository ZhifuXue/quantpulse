@echo off
chcp 65001 >nul
title QuantPulse 脉动量化 — 全国券商/外汇一键实盘连接小助手 (Windows)
color 0B
setlocal EnableDelayedExpansion

set "BASE_DIR=%~dp0"

echo ================================================================
echo   QuantPulse 脉动量化 — 小白一键实盘连接小助手 (Windows)
echo   支持国投证券(原安信)/同花顺/全国100+券商 QMT 与 MT4/MT5
echo ================================================================
echo.
echo   小提示：最新版 QuantPulse 软件内「接入真实账户」已支持
echo   【一键自动扫描并后台直连】和【免客户端3秒实盘同步】，
echo   大多数用户直接在软件里点一下就行，无需手动开本窗口！
echo.

REM 1. 优先自动查找 QMT 自带 Python（内置 xtquant，免装任何包！）
set "QMT_PY="
for %%D in (C D E F) do (
  for /d %%P in ("%%D:\*QMT*" "%%D:\*国投*" "%%D:\*安信*" "%%D:\*国金*" "%%D:\*华泰*" "%%D:\*银河*" "%%D:\*国信*" "%%D:\*中信*" "%%D:\*招商*" "%%D:\*海通*") do (
    if exist "%%~P\bin.x64\python.exe" set "QMT_PY=%%~P\bin.x64\python.exe"
  )
)

set "PY_CMD="
if defined QMT_PY (
  set "PY_CMD="%QMT_PY%""
) else (
  where py >nul 2>&1 && (
    py -3 --version >nul 2>&1 && set "PY_CMD=py -3"
  )
  if not defined PY_CMD (
    where python >nul 2>&1 && (
      python --version >nul 2>&1 && set "PY_CMD=python"
    )
  )
)

if not defined PY_CMD (
  echo [提示] 检测到您电脑尚未安装 Python 3，也未检测到券商 QMT 自带 Python：
  echo   1. 若仅使用 MT4/MT5：在 QuantPulse 里直接点「一键自动安装插件并原生直连」即可，完全免 Python！
  echo   2. 若需本助手：下载安装 https://www.python.org/downloads/ 并勾选 "Add python.exe to PATH"。
  echo.
  pause
  exit /b 1
)

echo [就绪] 已自动匹配 Python 环境：%PY_CMD%
echo.
echo 请选择您要连接的真实交易软件（输入数字后按回车）：
echo.
echo   [1] A股 - 全自动扫描（自动识别国投证券/原安信/华泰/同花顺/QMT，推荐）
echo   [2] A股 - 指定券商 miniQMT（支持国投证券/安信/国金/华泰等，自动加载内置 xtquant）
echo   [3] A股 - 同花顺 / 通用券商客户端（xiadan.exe / 智远一户通 Tc.exe，端口 18668）
echo   [4] 黄金/外汇 - MetaTrader 5（端口 18675）
echo   [5] 黄金/外汇 - MetaTrader 4（零依赖，端口 18674）
echo   [0] 退出
echo.
set /p "CHOICE=请输入数字 [1/2/3/4/5/0] 并按回车: "

if "%CHOICE%"=="1" goto MODE_AUTO
if "%CHOICE%"=="2" goto MODE_QMT
if "%CHOICE%"=="3" goto MODE_THS
if "%CHOICE%"=="4" goto MODE_MT5
if "%CHOICE%"=="5" goto MODE_MT4
if "%CHOICE%"=="0" exit /b 0
echo 输入无效，请重新运行。
pause
exit /b 1

:MODE_AUTO
echo.
echo --- [1] 全自动识别本机 A 股券商客户端（国投证券/安信/同花顺/QMT 通用） ---
set /p "BROKER_NAME=请输入您的券商名称（如 国投证券，直接回车默认 通用A股券商）: "
if "%BROKER_NAME%"=="" set "BROKER_NAME=通用A股券商"
set /p "ACC_ID=如使用 QMT 请输入资金账号（用同花顺/智远一户通可直接回车留空）: "
set /p "TOKEN_IN=请设置连接口令（也可直接回车留空）: "
echo [启动中] 正在自动扫描本机客户端并启动本地服务 http://127.0.0.1:18668 ...
if "%TOKEN_IN%"=="" (
  %PY_CMD% "%BASE_DIR%ths\quantpulse_ths_qmt_bridge.py" --mode auto --port 18668 --broker-name "%BROKER_NAME%" --account-id "%ACC_ID%"
) else (
  %PY_CMD% "%BASE_DIR%ths\quantpulse_ths_qmt_bridge.py" --mode auto --port 18668 --broker-name "%BROKER_NAME%" --account-id "%ACC_ID%" --token "%TOKEN_IN%"
)
pause
exit /b 0

:MODE_QMT
echo.
echo --- [2] 连接券商 miniQMT（国投/安信/国金/华泰等，自动加载 QMT 内置 xtquant） ---
set /p "BROKER_NAME=请输入券商名称（如 国投证券，直接回车跳过）: "
set /p "IN_QMT=请输入 QMT 目录或 userdata_mini 路径（直接回车自动扫描本机）: "
set /p "ACC_ID=请输入您的券商资金账号（留空尝试自动识别）: "
set /p "PORT_IN=请输入本地端口（连同花顺/全券商选 18668，连腾讯选 18666，默认 18668）: "
if "%PORT_IN%"=="" set "PORT_IN=18668"
set /p "TOKEN_IN=请设置连接口令（也可直接回车留空）: "
echo [启动中] 正在连接 miniQMT，成功后保持本窗口别关，回 QuantPulse 点「立即测试连通」！
%PY_CMD% "%BASE_DIR%ths\quantpulse_ths_qmt_bridge.py" --mode qmt --port %PORT_IN% --broker-name "%BROKER_NAME%" --qmt-path "%IN_QMT%" --account-id "%ACC_ID%" --token "%TOKEN_IN%"
pause
exit /b 0

:MODE_THS
echo.
echo --- [3] 连接同花顺 / 通用券商独立下单（覆盖国投证券[老版安信]及全国 100+ 券商） ---
echo [重要提醒] 请先打开同花顺 xiadan.exe 或券商独立下单软件并登录，交易期间不要最小化窗口！
%PY_CMD% -m pip install --quiet easytrader 2>nul
set /p "BROKER_NAME=请输入券商名称（如 国投证券，直接回车跳过）: "
set /p "IN_XD=请输入 xiadan.exe 或 Tc.exe 路径（直接回车自动扫描本机）: "
set /p "TOKEN_IN=请设置连接口令（也可直接回车留空）: "
echo [启动中] 正在连接客户端 http://127.0.0.1:18668 ...
%PY_CMD% "%BASE_DIR%ths\quantpulse_ths_qmt_bridge.py" --mode universal --port 18668 --broker-name "%BROKER_NAME%" --xiadan-path "%IN_XD%" --token "%TOKEN_IN%"
pause
exit /b 0

:MODE_MT5
echo.
echo --- [4] 连接 MetaTrader 5（外汇 / 黄金 · 提示：软件内已支持免 Python 原生直连！） ---
%PY_CMD% -m pip install --quiet MetaTrader5
set /p "TOKEN_IN=请设置连接口令（也可直接回车留空）: "
%PY_CMD% "%BASE_DIR%mt5\quantpulse_mt5_bridge.py" --port 18675 --token "%TOKEN_IN%"
pause
exit /b 0

:MODE_MT4
echo.
echo --- [5] 连接 MetaTrader 4（提示：软件内已支持免 Python 原生直连！） ---
set /p "TOKEN_IN=请设置连接口令（也可直接回车留空）: "
%PY_CMD% "%BASE_DIR%mt4\quantpulse_mt4_bridge.py" --port 18674 --token "%TOKEN_IN%"
pause
exit /b 0
