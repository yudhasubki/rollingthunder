@echo off
setlocal

set "RT_REPO=%ROLLINGTHUNDER_REPO%"
if "%RT_REPO%"=="" set "RT_REPO=yudhasubki/rollingthunder"

where powershell >nul 2>&1
if errorlevel 1 (
	echo [rollingthunder] error: PowerShell is required to run this installer.
	exit /b 1
)

powershell -NoProfile -ExecutionPolicy Bypass -Command "$ProgressPreference='SilentlyContinue'; iex (irm 'https://raw.githubusercontent.com/%RT_REPO%/main/scripts/install.ps1')"
set "EXIT_CODE=%ERRORLEVEL%"

endlocal & exit /b %EXIT_CODE%
