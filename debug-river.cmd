@echo off
setlocal
pushd "%~dp0" || exit /b 1
"%~dp0cozy_farm.exe" --river-debug --growth 60
set "rc=%errorlevel%"
popd
exit /b %rc%
