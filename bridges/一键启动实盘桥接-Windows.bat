@echo off
chcp 65001 >nul
title QuantPulse 脉动量化 — 一键实盘连接小助手 (Windows)
color 0B
setlocal EnableDelayedExpansion

set "BASE_DIR=%~dp0"

echo ================================================================
echo     QuantPulse 脉动量化 — 小白一键实盘连接小助手 (Windows)
echo ================================================================
echo.
echo   这个小助手只在您自己电脑里运行 (127.0.0.1)，绝不上传任何密码。
echo   运行成功后，请保持这个窗口打开，回到 QuantPulse 点「测试连通」即可！
echo.

REM 1. 检测 Python 3
set "PY_CMD="
where py >nul 2>&1 && (
  py -3 --version >nul 2>&1 && set "PY_CMD=py -3"
)
if not defined PY_CMD (
  where python >nul 2>&1 && (
    python --version >nul 2>&1 && set "PY_CMD=python"
  )
)

if not defined PY_CMD (
  echo [提示] 检测到您的电脑还没有安装 Python 3（只需要装一次，1 分钟搞定）：
  echo.
  echo   1. 打开浏览器下载安装：https://www.python.org/downloads/
  echo   2. 安装第一页底部，务必勾选 "Add python.exe to PATH"！
  echo   3. 安装完成后，重新双击本文件即可。
  echo.
  pause
  exit /b 1
)

echo [就绪] 已检测到 Python 环境：%PY_CMD%
echo.
echo 请选择您要连接的真实交易软件（输入数字后按回车）：
echo.
echo   [1] A股 - 券商 miniQMT（华泰/国金/国信/银河等，最稳推荐，端口 18666）
echo   [2] A股 - 同花顺独立下单 xiadan.exe（端口 18668）
echo   [3] 黄金/外汇 - MetaTrader 5（最简单推荐，端口 18675）
echo   [4] 黄金/外汇 - MetaTrader 4（无需装依赖，需先拖入 EA，端口 18674）
echo   [0] 退出
echo.
set /p "CHOICE=请输入数字 [1/2/3/4/0] 并按回车: "

if "%CHOICE%"=="1" goto MODE_QMT
if "%CHOICE%"=="2" goto MODE_THS
if "%CHOICE%"=="3" goto MODE_MT5
if "%CHOICE%"=="4" goto MODE_MT4
if "%CHOICE%"=="0" exit /b 0
echo.
echo 输入无效，请重新双击本文件并输入 1、2、3 或 4。
pause
exit /b 1

:MODE_QMT
echo.
echo --- [1] 连接券商 miniQMT（请先登录您的券商 QMT 极简交易端） ---
echo 正在检查并自动安装必要组件 xtquant ...
%PY_CMD% -m pip install --quiet xtquant
set "QMT_PATH=C:\国金证券QMT交易端\userdata_mini"
set /p "IN_QMT=请输入 QMT 的 userdata_mini 文件夹路径（直接回车使用默认 %QMT_PATH%）: "
if not "%IN_QMT%"=="" set "QMT_PATH=%IN_QMT%"
set /p "ACC_ID=请输入您的券商资金账号: "
set /p "PORT_IN=请输入本地端口（连腾讯选 18666，连同花顺选 18668，直接回车默认 18666）: "
if "%PORT_IN%"=="" set "PORT_IN=18666"
set /p "TOKEN_IN=请设置一个连接口令（可随便填如 123456，也可直接回车留空）: "
echo.
echo [启动中] 正在连接 miniQMT，成功后请保持本窗口不要关闭！
echo 回到 QuantPulse - 交易接口与AI - 模式选「bridge」- 填 http://127.0.0.1:%PORT_IN% 点「测试连通」即可。
echo.
if "%TOKEN_IN%"=="" (
  %PY_CMD% "%BASE_DIR%ths\quantpulse_ths_qmt_bridge.py" --mode qmt --port %PORT_IN% --qmt-path "%QMT_PATH%" --account-id "%ACC_ID%"
) else (
  %PY_CMD% "%BASE_DIR%ths\quantpulse_ths_qmt_bridge.py" --mode qmt --port %PORT_IN% --qmt-path "%QMT_PATH%" --account-id "%ACC_ID%" --token "%TOKEN_IN%"
)
echo.
echo [已停止] 如果报错，请检查 miniQMT 是否已登录、路径与资金账号是否正确。
pause
exit /b 0

:MODE_THS
echo.
echo --- [2] 连接同花顺独立下单 xiadan.exe ---
echo [重要提醒] 请先打开同花顺下单软件并登录券商，交易期间千万不要最小化下单窗口！
echo 正在检查并自动安装必要组件 easytrader ...
%PY_CMD% -m pip install --quiet easytrader
set "XIADAN_PATH=C:\同花顺软件\同花顺\xiadan.exe"
set /p "IN_XD=请输入 xiadan.exe 完整路径（直接回车使用默认 %XIADAN_PATH%）: "
if not "%IN_XD%"=="" set "XIADAN_PATH=%IN_XD%"
set /p "TOKEN_IN=请设置一个连接口令（也可直接回车留空）: "
echo.
echo [启动中] 正在连接同花顺下单客户端，成功后请保持本窗口不要关闭！
echo 回到 QuantPulse - 交易接口与AI - 同花顺 - 模式选「bridge」- 填 http://127.0.0.1:18668 点「测试连通」。
echo.
if "%TOKEN_IN%"=="" (
  %PY_CMD% "%BASE_DIR%ths\quantpulse_ths_qmt_bridge.py" --mode ths --port 18668 --xiadan-path "%XIADAN_PATH%"
) else (
  %PY_CMD% "%BASE_DIR%ths\quantpulse_ths_qmt_bridge.py" --mode ths --port 18668 --xiadan-path "%XIADAN_PATH%" --token "%TOKEN_IN%"
)
echo.
echo [已停止] 如果报错，请确认同花顺独立下单软件已打开并完成登录。
pause
exit /b 0

:MODE_MT5
echo.
echo --- [3] 连接 MetaTrader 5（外汇 / 黄金） ---
echo [重要提醒] 请先打开 MT5 电脑端并点亮顶部「算法交易 (Algo Trading)」绿色开关！
echo 正在检查并自动安装官方组件 MetaTrader5 ...
%PY_CMD% -m pip install --quiet MetaTrader5
set /p "TOKEN_IN=请设置一个连接口令（也可直接回车留空）: "
echo.
echo [启动中] 正在连接 MT5，成功后请保持本窗口不要关闭！
echo 回到 QuantPulse - 交易接口与AI - MetaTrader 5 - 确认地址 http://127.0.0.1:18675 点「测试连通」。
echo.
if "%TOKEN_IN%"=="" (
  %PY_CMD% "%BASE_DIR%mt5\quantpulse_mt5_bridge.py" --port 18675
) else (
  %PY_CMD% "%BASE_DIR%mt5\quantpulse_mt5_bridge.py" --port 18675 --token "%TOKEN_IN%"
)
echo.
echo [已停止] 如果报错，请确认 MT5 桌面端已经打开并登录了账户。
pause
exit /b 0

:MODE_MT4
echo.
echo --- [4] 连接 MetaTrader 4（外汇 / 黄金 · 零依赖） ---
echo [重要提醒] 请先将 mt4\QuantPulse_MT4_Bridge.mq4 放入 MT4 的 MQL4\Experts 并拖到图表上，
echo            勾选「允许实时自动交易」并点亮顶部「自动交易」（图表右上角出现笑脸）。
set /p "TOKEN_IN=请设置一个连接口令（也可直接回车留空）: "
echo.
echo [启动中] 正在启动 MT4 零依赖连接助手，成功后请保持本窗口不要关闭！
echo 回到 QuantPulse - 交易接口与AI - MetaTrader 4 - 确认地址 http://127.0.0.1:18674 点「测试连通」。
echo.
if "%TOKEN_IN%"=="" (
  %PY_CMD% "%BASE_DIR%mt4\quantpulse_mt4_bridge.py" --port 18674
) else (
  %PY_CMD% "%BASE_DIR%mt4\quantpulse_mt4_bridge.py" --port 18674 --token "%TOKEN_IN%"
)
echo.
echo [已停止] 按任意键关闭窗口。
pause
exit /b 0
