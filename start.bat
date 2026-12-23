@echo off
rem Switch the console to UTF-8, otherwise artex's accented output is garbled.
chcp 65001 >nul 2>&1
rem Echis supervisor script (Windows)
rem
rem Usage:
rem   start.bat                  run in the foreground (Ctrl-C to stop)
rem   start.bat -addr :9000      extra arguments go to artex unchanged
rem
rem It does one thing: run artex.exe and, when it exits, decide by the exit code whether to start it again.
rem
rem   0      stopped normally by the user  -> leave the loop
rem   75     the program asked to restart  -> run again at once ("one-click update" or "roll back" on the page)
rem   other  crash                         -> run again after a backoff (1->2->4... up to 60 seconds)
rem
rem Download, SHA256 check and swap are not here: artex does them on startup
rem (the selfupdate package). The script stays dumb; see the notes at the top of start.sh.

setlocal enabledelayedexpansion
cd /d "%~dp0"

set "BIN=artex.exe"
if not exist "%BIN%" (
	echo [artex] executable %BIN% not found 1>&2
	exit /b 1
)

set "RESTART_CODE=75"
set "MAX_DELAY=60"
set /a delay=1

:loop
"%BIN%" %*
set "code=!ERRORLEVEL!"

if "!code!"=="0" (
	echo [artex] exited normally
	exit /b 0
)

if "!code!"=="%RESTART_CODE%" (
	rem Update/rollback ready: artex does the swap on its next start.
	echo [artex] restart requested, applying the new version...
	set /a delay=1
	goto loop
)

echo [artex] exited with an error ^(code=!code!^), restarting in !delay!s 1>&2
rem timeout fails when the console is redirected, so ping does the waiting (N seconds need N+1 pings).
set /a pings=!delay!+1
ping -n !pings! 127.0.0.1 >nul 2>&1
set /a delay=!delay!*2
if !delay! gtr %MAX_DELAY% set /a delay=%MAX_DELAY%
goto loop
