@echo off
cd /d G:\XSC\Docker\stacks\grok2api\frontend
E:\usr\local\pnpm.cmd build > G:\XSC\Docker\stacks\grok2api\frontend-build.log 2>&1
echo EXIT:%ERRORLEVEL% >> G:\XSC\Docker\stacks\grok2api\frontend-build.log

