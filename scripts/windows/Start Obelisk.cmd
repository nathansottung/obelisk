@echo off
rem Starts Obelisk from this folder. Obelisk opens your browser by itself.
rem It always uses the default data folder, unless you add -data and a folder.
rem Close this window to stop Obelisk. Any extra words are passed to obelisk.exe.
setlocal EnableExtensions
cd /d "%~dp0"
set "OBELISK_EXE=obelisk.exe"
if not exist "%OBELISK_EXE%" for %%F in (obelisk-windows-*.exe) do set "OBELISK_EXE=%%F"
if not exist "%OBELISK_EXE%" goto :missing
rem On a computer that has never run Obelisk there is no data folder yet, so the
rem first start creates its settings. Later starts never do.
set "OBELISK_FIRST="
if "%~1"=="" if not exist "%USERPROFILE%\.obelisk\" if not exist "%USERPROFILE%\.mnemo\" set "OBELISK_FIRST=-init-config"
"%~dp0%OBELISK_EXE%" %OBELISK_FIRST% %*
set "OBELISK_RC=%ERRORLEVEL%"
echo.
echo Obelisk has stopped. Exit code: %OBELISK_RC%
pause
exit /b %OBELISK_RC%
:missing
echo "Obelisk.exe is not in this folder: %~dp0"
echo Unzip the whole package first, then start Obelisk from the unzipped folder.
pause
exit /b 1
