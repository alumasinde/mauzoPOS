@echo off
rem Mauzo POS: one command to run everything.  dev ^| dev build ^| dev doctor ^| dev -h
cd /d "%~dp0backend" || exit /b 1
go run ./cmd/dev %*
