@echo off
REM WiFi Sentinel - Windows launcher. Double-click to start.
chcp 65001 >nul
cd /d "%~dp0"
"%~dp0wifisentinel.exe" run --replace
pause
