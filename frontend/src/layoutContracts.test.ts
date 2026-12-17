import { describe, expect, it } from 'vitest'
// @ts-expect-error Vitest runs in Node; the app intentionally has no Node type dependency.
import { readFileSync } from 'node:fs'

const stylesheet = readFileSync('public/style.css', 'utf8')
const app = readFileSync('src/App.vue', 'utf8')

describe('live layout contract', () => {
  it('keeps a usable minimum width for the live player column', () => {
    expect(stylesheet).toContain('minmax(280px, 1fr)')
    expect(stylesheet).toMatch(/\.player \.playback-view\s*\{[^}]*aspect-ratio:\s*16 \/ 9/s)
  })

  it('uses a breakpoint for a stacked player layout on narrow windows', () => {
    expect(stylesheet).toMatch(/@media \(max-width: 900px\)[\s\S]*grid-template-areas:[\s\S]*"player"[\s\S]*"groups"[\s\S]*"channels"/)
  })
})

describe('vod layout contract', () => {
  it('shares one rhythm between the card grid and the category rail', () => {
    expect(stylesheet).toMatch(/--content-col:\s*148px;/)
    expect(stylesheet).toMatch(/--content-gap:\s*0\.75rem;/)
    expect(stylesheet).toMatch(/--vod-rail:\s*128px;/)

    // 卡片列宽、卡片间距、卡片内边距统一走 token，不再散落字面量。
    expect(stylesheet).toMatch(/\.content-card-grid\s*\{[^}]*grid-template-columns:\s*repeat\(auto-fill, minmax\(min\(100%, var\(--content-col\)\), 1fr\)\);/s)
    expect(stylesheet).toMatch(/\.content-card-grid\s*\{[^}]*gap:\s*var\(--content-gap\);/s)
    expect(stylesheet).toMatch(/\.content-card-grid\s*\{[^}]*padding:\s*var\(--content-gap\);/s)

    // 点播页必须重新声明 padding：.vod-main ul { padding: 0 } 的特异性更高，
    // 不重新声明会让卡片贴着面板边框，和侧栏的留白对不上。
    expect(stylesheet).toMatch(/\.vod-main ul\.content-card-grid\s*\{[^}]*padding:\s*var\(--content-gap\);/s)

    // 侧栏宽度与内边距同样走 token，两个面板的留白节奏一致。
    expect(stylesheet).toMatch(/\.vod-layout\s*\{[^}]*grid-template-columns:\s*var\(--vod-rail\) minmax\(0, 1fr\);[^}]*gap:\s*var\(--content-gap\);/s)
    expect(stylesheet).toMatch(/\.vod-cats\s*\{[^}]*padding:\s*var\(--content-gap\);/s)
  })

  it('keeps the category rail narrower than a single card column', () => {
    const px = (re: RegExp) => Number(stylesheet.match(re)![1])
    expect(px(/--vod-rail:\s*(\d+)px/)).toBeLessThan(px(/--content-col:\s*(\d+)px/))
  })

  it('keeps a single vod item at the configured card width', () => {
    // auto-fit 折叠掉空列后会把唯一卡片拉伸到整行；auto-fill 保留固定列宽。
    expect(stylesheet).toMatch(/\.vod-main ul\.content-card-grid\s*\{[^}]*grid-template-columns:\s*repeat\(auto-fill, minmax\(min\(100%, var\(--content-col\)\), 1fr\)\);/s)
  })

  it('sizes each poster row to the full poster height', () => {
    // 海报卡靠 aspect-ratio 定高，行高由自动网格行推出来。overflow: hidden 会把卡片变成
    // 滚动容器，浏览器就不拿 aspect-ratio 去撑那一行：1280×800 下行只有 168px、海报有
    // 255px，整列海报互相压在一起。overflow: clip 同样裁掉圆角外的溢出，但不是滚动
    // 容器，行高回到海报的真实高度，row-gap 才真的生效。
    expect(stylesheet).toMatch(/\.content-card-grid \.content-card\s*\{[^}]*overflow:\s*clip;/s)
  })

  it('leaves a gap between the progress mask and the title mask', () => {
    // 两个蒙层都绝对钉在卡底：标题在 bottom:0.35rem，整高约 1.67rem（0.98rem×1.25 行高
    // + 0.44rem 上下内边距），顶边离卡底约 2.02rem。进度蒙层的 bottom 必须比标题的 bottom
    // 高出至少 2rem（标题整高 + 一点空隙），否则两块黑底蒙层会像素级黏在一起。
    const rem = (sel: RegExp) => Number(stylesheet.match(sel)![1])
    const titleBottom = rem(/\.content-card-title\s*\{[^}]*bottom:\s*([\d.]+)rem/s)
    const progBottom = rem(/\.content-card-progress\s*\{[^}]*bottom:\s*([\d.]+)rem/s)
    expect(progBottom - titleBottom).toBeGreaterThanOrEqual(2)
  })
})

describe('library playlist layout contract', () => {
  it('keeps symmetric card padding and a narrow vertical scrollbar', () => {
    expect(stylesheet).toMatch(/\.library-body\s*\{[^}]*gap:\s*6px;/s)
    expect(stylesheet).toMatch(/\.library-side\s*\{[^}]*padding-left:\s*0;[^}]*padding-right:\s*12px;/s)
    // 细滚动条已统一为全局规则（直播页风格），不再按面板逐一声明
    expect(stylesheet).toMatch(/\*::-webkit-scrollbar\s*\{[^}]*width:\s*6px;[^}]*height:\s*6px;/s)
  })
})

describe('card badge theme contract', () => {
  // 相对亮度（WCAG），用来断言字面量颜色是浅色
  const relLum = (hex: string) => {
    const expand = (h: string) => h.length === 3 ? h.split('').map(c => c + c) : h.match(/.{2}/g)!
    const [r, g, b] = expand(hex).map(c => parseInt(c, 16))
    const f = (c: number) => { c /= 255; return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4) }
    return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b)
  }

  it('keeps card badge text light under the wood theme', () => {
    // 木纹主题把 --text-white 改成深棕 #1a1208（给浅色面板用的强字色）。
    // 徽标底是半透明黑蒙层 rgba(0,0,0,0.58)，深棕字配深底看不清。
    // 必须给徽标单独钉一个浅色字面量，不能继续吃 --text-white。
    const m = stylesheet.match(/\[data-theme="wood"\] \.content-card-badge\s*\{[^}]*color:\s*#([0-9a-fA-F]{3,8});/s)
    expect(m, '缺少 wood 主题 .content-card-badge 颜色覆盖').not.toBeNull()
    expect(relLum(m![1])).toBeGreaterThan(0.5)
  })
})

describe('web player controls contract', () => {
  it('lets every interactive control receive clicks through the overlay', () => {
    // 覆盖层是 pointer-events: none，只给交互元素单独放行。漏掉任何可点元素
    // （曾经的 select、后来的倍速菜单 <li>、音量悬停弹层）都会让点击穿透到
    // <video>，表现为「点控件却触发了播放/暂停」。
    expect(stylesheet).toMatch(/\.player-controls button,\s*\.player-controls input,\s*\.player-controls \.rate-menu,\s*\.player-controls \.volume-menu\s*\{\s*pointer-events:\s*auto;\s*\}/)
    // 菜单项自身不再单独设 pointer-events，靠父级 .rate-menu 的 auto 继承。
    expect(stylesheet).not.toMatch(/\.rate-menu li\s*\{[^}]*pointer-events:/s)
  })

  it('keeps the control bar tight against the bottom edge', () => {
    expect(stylesheet).toMatch(/\.player-bar\s*\{[^}]*bottom:\s*0\.15rem;/s)
    expect(stylesheet).toMatch(/\.player-tools\s*\{[^}]*top:\s*0\.2rem;/s)
  })

  it('keeps the player controls fully transparent (no background band, no blur)', () => {
    expect(stylesheet).toMatch(/\.player-bar\s*\{[^}]*background:\s*transparent;/s)
    // 控件条/工具按钮不得用 backdrop-filter 压住画面（主题面板的模糊不受影响）
    const controlRules = stylesheet.match(/\.player-(?:bar|tools)[^{]*\{[^}]*\}/g) ?? []
    expect(controlRules.length).toBeGreaterThan(0)
    expect(controlRules.join('\n')).not.toContain('backdrop-filter')
  })

  it('renders progress and volume sliders without the opaque native track', () => {
    expect(stylesheet).toMatch(/\.ctrl-seek,\s*\.ctrl-volume\s*\{[^}]*appearance:\s*none;/)
    expect(stylesheet).toMatch(/\.ctrl-seek::-webkit-slider-runnable-track,[\s\S]*?background:\s*rgba\(255, 255, 255, 0\.28\);/)
  })
})

describe('源配置历史滚动契约', () => {
  // 纯 CSS 的 translateX(-40%) 对每一项都生效，短配置也会被滑走。
  // 改为 scrollxEnter/Leave 后按真实溢出量决定是否滚动。
  it('只在配置真正溢出时滚动', () => {
    expect(stylesheet).not.toMatch(/\.src-history-item:hover \.src-ref\s*\{[^}]*animation:/s)
    const refs = app.match(/class="src-ref"[^>]*@mouseenter="scrollxEnter"/g) ?? []
    expect(refs.length).toBe(2) // 点播源历史 + 直播源历史
  })
})

describe('搜索历史下拉框契约', () => {
  // 下拉框与外显历史区同起点同宽度：末尾被裁掉一半的历史词也算在可见宽度里。
  it('与外显历史区同宽', () => {
    expect(app).toContain('ref="searchHistoryInline"')
    expect(app).toMatch(/class="history-dropdown" :style="searchHistoryDropdownStyle"/)
    expect(app).toContain('width: `${box.clientWidth}px`')
  })

  // 与设置页历史下拉同款交互：展开后点下拉框/箭头之外的任意位置或按 Esc 收起；
  // 只在展开时挂监听，避免常驻 document 监听影响其他页面。
  it('点外部/按 Esc 收起', () => {
    expect(app).toContain('function onSearchHistoryDocClick')
    expect(app).toMatch(/el\?\.closest\('\.history-dropdown, \.search-history-toggle'\)/)
    expect(app).toContain("document.addEventListener('click', onSearchHistoryDocClick)")
    expect(app).toContain("document.removeEventListener('click', onSearchHistoryDocClick)")
    expect(app).toContain('function onSearchHistoryKeydown')
    expect(app).toContain('watch(searchHistoryExpanded,')
  })
})

describe('浮层主题契约', () => {
  // 两个下拉框（搜索历史 / 源配置历史）共用 .history-dropdown，
  // 必须和「关于我们」面板一样吃主题变量与主题浮层规则。
  it('下拉框与关于面板共用面板绘制', () => {
    expect(stylesheet).toMatch(/\.history-dropdown\s*\{[^}]*background:\s*var\(--panel\);/s)
    for (const theme of ['aurora', 'wood', 'ocean']) {
      expect(stylesheet).toContain(`[data-theme="${theme}"] .history-dropdown {`)
    }
    // 8bit 是方角像素风，浮层不能保留圆角
    expect(stylesheet).toMatch(/\[data-theme="8bit"\] \.history-dropdown\s*\{[^}]*border-radius:\s*0;/s)
  })
})

describe('证书一键豁免契约', () => {
  // 证书过期时不让用户复制站点再切设置页：错误条与失效弹窗都要能一键豁免并重试。
  it('错误条与失效弹窗都提供一键豁免', () => {
    expect(app).toContain("import { certErrorHost } from './tlsExempt'")
    expect(app).toMatch(/v-if="certExemptHost"[^>]*@click="exemptCertHost\(certExemptHost\)"/)
    expect(app).toMatch(/v-if="deadCertExemptHost"[^>]*@click="exemptCertHost\(deadCertExemptHost\)"/)
    expect(app).toContain('tlsRetry = reloadVodCategories')
    expect(app).toContain('tlsRetry = () => openVodDetail(item)')
  })

  it('设置页的豁免列表走历史配置同款下拉，添加后自动展开', () => {
    expect(app).toContain('豁免历史')
    expect(app).toContain('收起历史')
    // 三个历史下拉共用单一开合状态：添加豁免后把当前展开项切到 tls。
    expect(app).toContain("sourceHistoryOpen.value = 'tls'")
  })
})

describe('错误展示去重契约', () => {
  // 用户多次反馈同一个错误在上下两处同时出现：原始错误文本只留在底部错误条。
  it('同一个错误不在页面上重复展示', () => {
    expect(app.match(/v-if="errMsg"/g) ?? []).toHaveLength(1)
    expect(app).not.toContain('分类加载失败：{{ vodCategoryError }}')
    expect(app).toMatch(/v-else-if="vodCategoryError"[^>]*>分类加载失败</)
  })
})

describe('错误浮层可读性契约', () => {
  // 错误横幅原来用 12% 半透明红底，背后正文会透出来导致读不清。
  it('错误浮层使用不透明底色', () => {
    expect(stylesheet).toMatch(/\.error-box\s*\{[^}]*background:\s*var\(--error-bg\);/s)
    expect(stylesheet).toMatch(/:root\s*\{[^}]*--error-bg:/s)
    // 木纹是浅色主题，错误浮层要换成浅底深红字
    expect(stylesheet).toMatch(/\[data-theme="wood"\]\s*\{[^}]*--error-bg:/s)
  })
})

describe('点播列表底部契约', () => {
  // 到底后「继续加载」按钮保留但禁用并改文案，分割线移到两个按钮上方。
  it('到底状态保留按钮并把分割线放在按钮上方', () => {
    expect(app).toContain("vodListEnd ? '已加载完'")
    expect(app).toContain(':disabled="vodListLoading || vodListEnd"')
    expect(stylesheet).toMatch(/\.vod-list-footer\s*\{[^}]*flex-direction:\s*column;/s)
    expect(stylesheet).toMatch(/\.vod-list-actions\s*\{[^}]*display:\s*flex;/s)
  })

  // 只有一页或没有内容（从未翻到第 2 页）时不出按钮，只留分割线。
  it('单页或空列表不展示按钮', () => {
    expect(app).toContain('v-if="vodHasMore || vodPage > 1"')
  })

  // 分割线跟着真实滚动位置：到最底才出现，往回划立刻消失；无内容/单页也显示。
  it('分割线只在全部内容滑到最底时出现', () => {
    expect(app).toContain('v-if="vodListEnd" class="vod-list-end" :class="{ visible: vodListAtBottom }"')
    expect(app).toContain('@at-bottom-change="onVodListScroll"')
    expect(app).toContain('vodListRef.value?.isAtBottom()')
    // 用 visibility 占位显形，避免出现/隐藏改变 footer 高度导致闪烁
    expect(stylesheet).toMatch(/\.vod-list-end\s*\{[^}]*visibility:\s*hidden;/s)
    expect(stylesheet).toMatch(/\.vod-list-end\.visible\s*\{[^}]*visibility:\s*visible;/s)
    // 列表只要纵向滚动，避免空列表/单页时多出横向滚动条
    expect(stylesheet).toMatch(/\.vod-main ul\s*\{[^}]*overflow-x:\s*hidden;/s)
  })
})

describe('源导入状态契约', () => {
  // 点播与直播共用一套导入流程，但按钮文案必须各管各的。
  it('点播与直播的导入中状态互不影响', () => {
    expect(app).toContain("importingKind === 'vod' ? '导入中…' : '导入'")
    expect(app).toContain("importingKind === 'live' ? '导入中…' : '导入'")
  })
})

describe('内容列表布局契约', () => {
  // 观看记录 / 收藏 / 点播列表 / 搜索结果四处共用 ContentCardList 与 .content-row，
  // 列表模式统一两行。若又出现按页面分叉的行样式，说明有人绕开了组件。
  it('四处内容列表共用一套行样式', () => {
    expect(stylesheet).toMatch(/\.content-row\s*\{[^}]*cursor:\s*pointer;/s)
    expect(stylesheet).toMatch(/\.content-row-info\s*\{[^}]*flex-direction:\s*column;/s)
    expect(stylesheet).toMatch(/\.content-row-info \.sub\s*\{[^}]*color:\s*var\(--text-dim\);/s)

    // 旧的两套样式已并入 .content-row，不该复活。
    expect(stylesheet).not.toContain('.home-info')
    expect(stylesheet).not.toContain('.home-list li')
    expect(stylesheet).not.toContain('.favorites-list li')
  })

  // 直播频道列表仍走 .channel，别被上面的合并误伤。
  it('直播频道行样式不受内容列表合并影响', () => {
    expect(stylesheet).toMatch(/\.channel\s*\{/)
    expect(stylesheet).toMatch(/\.channel \.group\s*\{/)
  })
})

describe('搜索进度布局契约', () => {
  // 进度文案只允许浮在输入框右端：塞进搜索行会挤压输入框，换行到第二行
  // 会把下面的列表整体顶下去（搜索中内容跳动）。绝对定位两种毛病都没有。
  it('进度浮在输入框内，不参与布局', () => {
    const vodSearchForm = app.match(/<form class="search"[\s\S]*?<\/form>/g)?.find((f: string) => f.includes('vodQuery')) ?? ''
    expect(vodSearchForm).toContain('class="search-field"')
    expect(vodSearchForm).toContain('class="search-inline-progress"')
    expect(vodSearchForm).toContain('with-inline-progress')

    expect(stylesheet).toMatch(/\.search-field\s*\{[^}]*position:\s*relative;/s)
    expect(stylesheet).toMatch(/\.search-inline-progress\s*\{[^}]*position:\s*absolute;[^}]*right:\s*0\.6rem;[^}]*text-overflow:\s*ellipsis;/s)
    // 有进度时给输入区留出右侧空间，打的字不会被提示压住。
    expect(stylesheet).toMatch(/\.search input\.with-inline-progress\s*\{[^}]*padding-right:/s)
  })
})

describe('详情返回恢复现场契约', () => {
  // 之前只按「选中条目居中」恢复，卡片原本靠边时返回就差了半屏（多次反馈的跳动）。
  // 现在离开前记下真实滚动偏移，返回时原样恢复；居中是拿不到偏移时的兜底。
  it('离开前记偏移（在任何请求之前），返回时按偏移恢复', () => {
    const captureAt = app.indexOf('searchScrollTop.value = searchListRef.value?.getScrollTop() ?? 0')
    const fetchAt = app.indexOf('const d = await ShellService.VodDetail(site, item.ID)')
    expect(captureAt).toBeGreaterThan(-1)
    expect(fetchAt).toBeGreaterThan(captureAt)

    expect(app).toContain('searchListRef.value?.restoreScroll(top, index)')
    expect(app).toContain('searchListRef.value?.scrollToIndex(index)')
  })
})

describe('停止播放不阻塞页面切换契约', () => {
  // 从详情返回搜索结果要立刻切页面；StopPlayback 是 mpv 的 IPC 往返，
  // mpv 主循环忙时要等到命令应答超时（15s），await 它会把整页切换卡住几秒。
  it('stopPlayback 不等待后端的暂停应答', () => {
    expect(app).toContain('void ShellService.StopPlayback(token).catch(() => {})')
    const stopFn = app.match(/async function stopPlayback[\s\S]*?\n\}/)
    expect(stopFn).not.toBeNull()
    expect(stopFn![0]).not.toContain('await ShellService.StopPlayback')
  })
})

describe('筛选弹层可读性契约', () => {
  // 筛选弹层浮在点播海报之上；半透明主题下 var(--panel) 透出海报会读不清筛选项。
  // 弹层卡片必须做背景模糊（毛玻璃），并同时写 -webkit- 前缀：
  // Linux 的 WebKitGTK 只认带前缀的 backdrop-filter。
  it('筛选卡片对背景做毛玻璃模糊（含 -webkit- 前缀）', () => {
    const card = stylesheet.match(/\.vod-filter-card\s*\{[^}]*\}/s)
    expect(card).not.toBeNull()
    expect(card![0]).toMatch(/(?<!-webkit-)backdrop-filter:\s*blur\(/)
    expect(card![0]).toMatch(/-webkit-backdrop-filter:\s*blur\(/)
  })
})

describe('设置页历史下拉开合契约', () => {
  // 三个「历史」下拉必须共享一套开合：同时只展开一个，点外部/按 Esc 全部收起。
  // 之前各自为政，能同时展开三个并互相重叠，点空白也不消失。
  it('三个历史按钮走互斥开合，并注册外部点击/Esc 收起', () => {
    expect(app).toContain("toggleSourceHistory('vod')")
    expect(app).toContain("toggleSourceHistory('live')")
    expect(app).toContain("toggleSourceHistory('tls')")
    expect(app).toContain('function closeSourceHistory()')
    expect(app).toContain('function toggleSourceHistory(kind: SourceHistoryKind)')
    expect(app).toMatch(/document\.addEventListener\('click', onSourceHistoryDocClick\)/)
    expect(app).toMatch(/e\.key === 'Escape'/)
    expect(app).toMatch(/el\?\.closest\('\.history-dropdown, \.src-history-toggle'\)/)
    const toggles = app.match(/class="src-history-toggle"/g) ?? []
    expect(toggles.length).toBe(3)
  })
})
