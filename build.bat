@echo off
REM Compila o Bateria Sem Fio (precisa do Go instalado: https://go.dev/dl/)
set GOOS=windows
set GOARCH=amd64
go build -trimpath -ldflags "-H windowsgui -s -w" -o dist\BateriaSemFio.exe . || exit /b 1
set GOARCH=arm64
go build -trimpath -ldflags "-H windowsgui -s -w" -o dist\BateriaSemFio-ARM64.exe . || exit /b 1
echo Pronto: pasta dist\
