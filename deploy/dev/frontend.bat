@echo off
title Dragz Frontend Dev
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0frontend.ps1" %*
set "RC=%ERRORLEVEL%"
echo.
echo Execution finished. This window will close in 3 seconds.
for /l %%i in (3,-1,1) do (
    echo Countdown: %%i / 3
    ping -n 2 127.0.0.1 >nul
)
exit /b %RC%
