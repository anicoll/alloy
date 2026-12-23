#!/bin/bash
# fcmp.sh DIR: functions whose result changes when the storage is always reused
cd $1; for v in orig forced; do (cd $v && go build -o ../$v.exe . && ../$v.exe > ../$v.txt); done; diff orig.txt forced.txt | grep '^<'
