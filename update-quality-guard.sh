#!/bin/bash
set -euo pipefail

echo "=== 开始更新质量守护最新代码 ==="

# 1. 停止服务
echo "停止服务..."
docker compose --profile quality-guard down

# 2. 更新代码
echo "拉取最新代码..."
git pull

# 3. 重建和启动
echo "重建并启动服务..."
docker compose --profile quality-guard up -d --build

echo "更新完成！"
echo "现在你可以打开质量守护页面测试检测功能了。"
echo "策略编辑里的模型已生效（可直接修改保存）"