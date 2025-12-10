#!/bin/bash

# =============================================================================
# kardianos/service 项目PR分析和管理工具
# 针对非仓库拥有者的实用方案
# =============================================================================

set -e

# 颜色输出
print_header() { echo -e "\033[35m=== $1 ===\033[0m"; }
print_success() { echo -e "\033[32m✅ $1\033[0m"; }
print_info() { echo -e "\033[34mℹ️  $1\033[0m"; }
print_warning() { echo -e "\033[33m⚠️  $1\033[0m"; }

REPO="kardianos/service"

# 获取当前PR状态
get_current_prs() {
    print_header "获取当前PR状态"

    print_info "正在获取开放的PR列表..."
    open_prs=$(curl -s "https://api.github.com/repos/$REPO/pulls?state=open&per_page=50" | jq -r '. | length')
    print_success "找到 $open_prs 个开放的Pull Requests"

    print_info "正在获取最近关闭的PR列表..."
    closed_prs=$(curl -s "https://api.github.com/repos/$REPO/pulls?state=closed&per_page=20" | jq -r '. | length')
    print_success "找到 $closed_prs 个最近关闭的Pull Requests"
}

# 显示重要PR
show_important_prs() {
    print_header "重要PR概览"

    echo "🔴 最近的开放PR（按重要性排序）:"
    curl -s "https://api.github.com/repos/$REPO/pulls?state=open&per_page=10" | jq -r '.[] |
        if (.title | contains("CI")) or (.title | contains("windows")) or (.title | contains("systemd")) then "  🔥 " else "  " end +
        "PR #\(.number): \(.title) (by \(.user.login))"'

    echo -e "\n🟢 最近的合并/关闭PR:"
    curl -s "https://api.github.com/repos/$REPO/pulls?state=closed&per_page=8" | jq -r '.[] |
        "  ✅ PR #\(.number): \(.title) (by \(.user.login))"'
}

# 为重要PR创建分析
analyze_key_prs() {
    print_header "关键PR分析"

    # 分析特定类型的PR
    print_info "分析CI相关PR..."
    curl -s "https://api.github.com/repos/$REPO/pulls?state=open&per_page=50" | jq -r '.[] |
        select(.title | contains("ci") or contains("CI")) |
        "  📋 PR #\(.number): \(.title)\n     作者: \(.user.login)\n     分支: \(.head.ref)\n     URL: \(.html_url)\n"' | head -20

    print_info "分析Windows相关PR..."
    curl -s "https://api.github.com/repos/$REPO/pulls?state=open&per_page=50" | jq -r '.[] |
        select(.title | contains("windows") or contains("Windows")) |
        "  🪟 PR #\(.number): \(.title)\n     作者: \(.user.login)\n     分支: \(.head.ref)\n     URL: \(.html_url)\n"' | head -20

    print_info "分析systemd相关PR..."
    curl -s "https://api.github.com/repos/$REPO/pulls?state=open&per_page=50" | jq -r '.[] |
        select(.title | contains("systemd") or contains("linux")) |
        "  🐧 PR #\(.number): \(.title)\n     作者: \(.user.login)\n     分支: \(.head.ref)\n     URL: \(.html_url)\n"' | head -20
}

# 生成PR处理建议
generate_pr_recommendations() {
    print_header "PR处理建议"

    cat << 'EOF'
基于分析结果，这里是推荐的PR处理策略：

🔥 高优先级PR（建议优先关注）：
  1. CI改进相关 - PR #407: Feat/add GitHub ci
  2. Windows权限优化 - PR #402: windows: reduce permission requirement
  3. Windows服务控制 - PR #394: Provide a way to control Windows service state
  4. systemd改进 - PR #387: systemd on linux - add KillMode, KillSignal

🟡 中等优先级PR：
  5. OpenRC改进 - PR #376: [OpenRC] Try to resolve the service
  6. 重启机制 - PR #374: Parameterize RestartSec for systemd
  7. 进程清理 - PR #371: Make sure that zombie processes are cleaned up

🟢 低优先级PR（可以合并后测试）：
  - 文档改进（typo修复）
  - 依赖更新（dependabot PRs）
  - 小的功能增强

📋 建议处理步骤：
  1. 克隆最新代码：git clone https://github.com/kardianos/service.git
  2. 为每个高优先级PR创建测试分支
  3. 手动应用PR中的代码更改
  4. 运行测试确保功能正常
  5. 逐个合并到主分支
EOF
}

# 创建实用工具
create_utility_scripts() {
    print_header "创建实用工具脚本"

    # 快速获取PR详情脚本
    cat > quick_pr_info.sh << 'EOF'
#!/bin/bash
# 快速获取特定PR信息

if [ -z "$1" ]; then
    echo "用法: ./quick_pr_info.sh <PR编号>"
    echo "示例: ./quick_pr_info.sh 407"
    exit 1
fi

PR_NUM=$1
REPO="kardianos/service"

echo "=== PR #$PR_NUM 详细信息 ==="
curl -s "https://api.github.com/repos/$REPO/pulls/$PR_NUM" | jq -r '
"标题: " + .title +
"\n作者: " + (.user.login // "N/A") +
"\n状态: " + (.state // "N/A") +
"\n创建时间: " + (.created_at[0:10] // "N/A") +
"\n最后更新: " + (.updated_at[0:10] // "N/A") +
"\n分支: " + (.head.ref // "N/A") + " -> " + (.base.ref // "N/A") +
"\nURL: " + (.html_url // "N/A") +
"\n描述: " + (.body // "无描述")
'

echo -e "\n=== PR #$PR_NUM 提交列表 ==="
curl -s "https://api.github.com/repos/$REPO/pulls/$PR_NUM/commits" | jq -r '.[] |
"- " + (.sha[0:8]) + ": " + (.commit.message | split("\n")[0]) + " (by " + (.author.login // "N/A") + ")"'
EOF

    # PR状态监控脚本
    cat > monitor_prs.sh << 'EOF'
#!/bin/bash
# 监控PR状态变化

REPO="kardianos/service"
OUTPUT_FILE="pr_status_$(date +%Y%m%d_%H%M%S).json"

echo "监控 $REPO 的PR状态..."
echo "输出文件: $OUTPUT_FILE"

# 获取所有PR状态
curl -s "https://api.github.com/repos/$REPO/pulls?state=all&per_page=100" > "$OUTPUT_FILE"

# 统计
open_count=$(jq '[.[] | select(.state == "open")] | length' "$OUTPUT_FILE")
closed_count=$(jq '[.[] | select(.state == "closed")] | length' "$OUTPUT_FILE")

echo "统计结果:"
echo "  - 开放PR: $open_count"
echo "  - 关闭PR: $closed_count"
echo "  - 总计: $((open_count + closed_count))"

echo -e "\n=== 最近的开放PR ==="
jq -r '.[] | select(.state == "open") | "PR #\(.number): \(.title) (by \(.user.login))"' "$OUTPUT_FILE" | head -10

echo -e "\n=== 最近的关闭PR ==="
jq -r '.[] | select(.state == "closed") | "PR #\(.number): \(.title) (by \(.user.login))"' "$OUTPUT_FILE" | head -5
EOF

    # 批量创建PR分支脚本（需要手动复制代码）
    cat > create_pr_branches.sh << 'EOF'
#!/bin/bash
# 为重要PR创建本地分支（手动应用代码）

REPO_DIR="service"
PR_LIST=(407 402 394 387)  # 高优先级PR列表

if [ ! -d "$REPO_DIR" ]; then
    echo "克隆仓库..."
    git clone https://github.com/kardianos/service.git "$REPO_DIR"
fi

cd "$REPO_DIR"

echo "为重要PR创建分支..."

for pr_num in "${PR_LIST[@]}"; do
    echo -e "\n=== 处理 PR #$pr_num ==="

    # 获取PR信息
    pr_info=$(curl -s "https://api.github.com/repos/kardianos/service/pulls/$pr_num")
    pr_title=$(echo "$pr_info" | jq -r '.title')
    pr_author=$(echo "$pr_info" | jq -r '.user.login')
    pr_branch=$(echo "$pr_info" | jq -r '.head.ref')

    echo "PR #$pr_num: $pr_title"
    echo "作者: $pr_author"
    echo "分支: $pr_branch"

    # 创建分支
    branch_name="pr-$pr_num-$(echo "$pr_title" | tr ' ' '-' | tr -cd '[:alnum:]-' | head -c 20)"
    git checkout -b "$branch_name"

    echo "分支创建完成: $branch_name"
    echo "请访问 https://github.com/kardianos/service/pull/$pr_num 查看代码更改"
    echo "然后手动应用更改到当前分支"

    git checkout master
done

echo -e "\n✅ 所有分支创建完成！"
echo "运行 'git branch' 查看创建的分支"
echo "请手动应用PR代码更改，然后进行测试"
EOF

    print_success "创建了以下实用脚本："
    echo "  - quick_pr_info.sh: 快速查看PR详情"
    echo "  - monitor_prs.sh: 监控PR状态变化"
    echo "  - create_pr_branches.sh: 创建PR分支（需要手动应用代码）"
}

# 主函数
main() {
    print_header "kardianos/service PR分析工具"

    get_current_prs
    show_important_prs
    analyze_key_prs
    generate_pr_recommendations
    create_utility_scripts

    print_header "完成！"
    print_success "已创建完整的PR管理工具包"
    print_info "下一步："
    echo "  1. 运行 './create_pr_branches.sh' 创建测试分支"
    echo "  2. 使用 './quick_pr_info.sh <PR编号>' 查看PR详情"
    echo "  3. 手动应用PR代码更改到对应分支"
    echo "  4. 测试并合并到主分支"
}

# 运行主函数
main "$@"
