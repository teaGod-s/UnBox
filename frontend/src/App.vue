<script setup lang="ts">
import { ref, computed, nextTick, onMounted, onBeforeUnmount, watch } from 'vue'
import { Events, Browser, Dialogs } from '@wailsio/runtime'
import { ShellService, type SourceInfo, type Section, type VodItem, type VodListPage, type EpisodeInfo, type VodMedia, type SourceRecord, type VodHistoryInfo, type VodFavoriteInfo, type UpdateInfo } from '../bindings/github.com/unbox/unbox/internal/shell'
import PlaybackView, { type PlaybackPlan, type PlaybackState } from './components/PlaybackView.vue'
import PreloadView from './components/PreloadView.vue'
import VodDetailHeader from './components/VodDetailHeader.vue'
import { clampEpisodePage, episodePageIndex, episodePageRanges, paginateEpisodes } from './episodes'
import { createLibraryThumbPipeline } from './libraryThumb'
import ContentCardList from './components/ContentCardList.vue'
import ThemedSelect from './components/ThemedSelect.vue'
import VodFilterPanel from './components/VodFilterPanel.vue'
import { contentCardStyleLabel, contentCardStyleOptions, normalizeContentCardStyle, type ContentCardStyle } from './contentCardStyle'
import { historyCardItem, type ContentCardItem } from './contentCardItem'
import { imgError, scrollxEnter, scrollxLeave } from './contentListDom'
import { createPlaybackSettings, PLAYBACK_SETTING_ITEMS, type PlaybackSettingKey, type PlaybackSettingsApi } from './playbackSettings'
import { VodAutomation, nextEpisodeInSource, sameNameEpisodeOnSource, type VodAutomationHost } from './playbackAutomation'
import { resolveSkipAction, type SkipRuntime, type VodSkipMarks } from './vodSkip'
import { initializeHomeState } from './startup'
import { isMpvUnavailableError, mpvInstallHint, playbackPlanForMode, resolvePlaybackFallback, shouldPauseStalePlayback, shouldRecordVodProgress, shouldShowMpvInstallPrompt, type ActivePlaybackSession, type PlaybackScope, type PlaybackStatus } from './playbackScope'
import { createVodSearchCache, isCurrentVodCategoryRequest, isVodSearchCacheValid, nextVodCategoryRequest, nextVodSearchRequest, pickResumeSeek, removeVodFavorite, removeVodHistory, removeVodSearchHistory, resolveVodSelection, shouldShowVodNoResults, upsertVodSearchHistory, vodBackTarget, vodResumeView, vodSearchQueryForReturn, type VodDetailOrigin, type VodSearchCache, type VodView } from './vodNavigation'
import { buildVodSourceDeadInfo, vodSourceDeadBackLabel, vodSourceDeadBackTarget, type VodSourceDeadInfo } from './vodSourceDead'
import { appendVodItems, hasNextVodPage, nextVodPage } from './vodPagination'
import { countLeadingStrong, sortVodSearchResults } from './vodSearchRelevance'
import { appliedFilter, availableFilterGroups, hasActiveFilter, initialSelections } from './vodFilters'
import { donationView, formatUpdatedAt, normalizeLeaderboard, type DonationStatus } from './donation'
import { certErrorHost } from './tlsExempt'
import { nextSourceHistory, SOURCE_HISTORY_CLOSED, type SourceHistoryKind, type SourceHistoryState } from './sourceHistory'
import DOMPurify from 'dompurify'

// 爱发电赞助主页
const DONATE_URL = 'https://afdian.com/a/teaGod'
const DEFAULT_DONOR_AVATAR = '/appicon.png'

interface ChannelInfo { ID: string; Name: string; Group: string; Logo: string; Favorited: boolean }
interface Progress { Stage: string; Message: string; Done: number; Total: number }
interface LibraryDir { Path: string; AddedAt: number }
interface LibraryItem { Path: string; Name: string; Dir: string; Ext: string; Size: number; MTime: number; Poster: string }

function bytesToBase64(bytes: Uint8Array): string {
  let binary = ''
  const chunkSize = 0x8000
  for (let offset = 0; offset < bytes.length; offset += chunkSize) {
    binary += String.fromCharCode(...bytes.subarray(offset, offset + chunkSize))
  }
  return btoa(binary)
}

const platform = ref('…')
const playerReady = ref(false)
const groups = ref<string[]>([])
const channels = ref<ChannelInfo[]>([])
const favorites = ref<ChannelInfo[]>([])
const activeGroup = ref('*')
const query = ref('')
const liveNowPlaying = ref('')
// 直播切频道的瞬态 toast：取代播放器上方「正在切换频道…」常驻文案。
const liveToast = ref('')
let liveToastTimer: ReturnType<typeof setTimeout> | null = null
function flashLiveToast(message: string): void {
  liveToast.value = message
  if (liveToastTimer !== null) clearTimeout(liveToastTimer)
  liveToastTimer = setTimeout(() => { liveToast.value = '' }, 2000)
}
const vodNowPlaying = ref('')
const importSummary = ref('')
const errMsg = ref('')
const importProgress = ref<Progress | null>(null)
const importingKind = ref<'' | 'vod' | 'live'>('')
const importing = computed(() => importingKind.value !== '')
const mode = ref<'home' | 'vod' | 'live' | 'library' | 'search' | 'favorites' | 'settings'>('home')
const sources = ref<SourceInfo[]>([])
const activeSite = ref('')
const activeLine = ref('')
const activeSource = ref('')
const detailSite = ref('')
const vodCategories = ref<Section[]>([])
const vodActiveCat = ref('')
// 点播筛选：draft 是弹层内未提交的选择；active 是已应用、当前列表正在使用的。
const vodFilterDraft = ref<Record<string, string>>({})
const vodFilterActive = ref<Record<string, string> | null>(null)
const vodFilterOpen = ref(false)
const vodFilterCard = ref<HTMLElement | null>(null)
const vodFilterToggle = ref<HTMLButtonElement | null>(null)
const vodListItems = ref<VodItem[]>([])
const vodSearchItems = ref<VodItem[]>([])
// 搜索结果列表的组件实例引用：详情页返回时用它恢复上次选中的滚动位置。
const searchListRef = ref<InstanceType<typeof ContentCardList> | null>(null)
// 进详情前记住选中的条目标号；返回搜索结果页时 scrollToIndex 定位到它。
const searchSelectedIndex = ref(-1)
// 同时记住列表的滚动偏移：按条目居中定位会和离开时的现场差半屏，
// 恢复偏移才是「原样回去」。
const searchScrollTop = ref(0)
// 渐进搜索结果按小窗口合并渲染（见 flushPendingSearchResults），避免逐事件重渲染。
let searchResultPending: VodItem[] = []
let searchResultTimer: ReturnType<typeof setTimeout> | null = null
const vodDetail = ref<VodMedia | null>(null)
const vodView = ref<VodView>('list')
const vodDetailOrigin = ref<VodDetailOrigin>('list')
const vodSearchCache = ref<VodSearchCache<VodItem> | null>(null)
const episodePage = ref(0)
const currentEpisodeID = ref('')
const episodePagination = ref<HTMLElement | null>(null)
const vodQuery = ref('')
const vodSearchHistory = ref<string[]>([])
const searchHistoryExpanded = ref(false)
const searchHistoryInline = ref<HTMLElement | null>(null)
const searchHistoryDropdownStyle = ref<Record<string, string>>({})
const vodFavorites = ref<VodFavoriteInfo[]>([])
const vodFavorited = ref(false)
const vodPage = ref(0)
const vodHasMore = ref(false)
const vodListEnd = ref(false)
// 列表是否真实滑到了最底：分割线只有「全部内容划到底」后才出现，往上划就消失。
const vodListAtBottom = ref(false)
const vodListLoading = ref(false)
const vodListRef = ref<InstanceType<typeof ContentCardList> | null>(null)
let vodCategoryRequest = 0
let vodListRequest = 0
const vodCategoryLoading = ref(false)
const vodCategoryError = ref('')
const livePlaybackPlan = ref<PlaybackPlan | null>(null)
const vodPlaybackPlan = ref<PlaybackPlan | null>(null)
const playbackOwner = ref<'live' | 'vod' | null>(null)
const activePlayback = ref<ActivePlaybackSession | null>(null)
const livePlaybackToken = ref(0)
const vodPlaybackToken = ref(0)
const livePlaybackStatus = ref<PlaybackStatus>('idle')
const vodPlaybackStatus = ref<PlaybackStatus>('idle')
const livePlaybackError = ref('')
const vodPlaybackError = ref('')
// 当前点播进度（秒）：换源续播与预载判断都用它，Web 由 progress 事件更新、mpv 由 playback:event 更新。
const vodPlaybackPosition = ref(0)
// 起播加载中：从发起播放到画面真正出现（首个 playing 事件）之间为真。
const vodPlayerLoading = ref(false)
// 跳过片头片尾：标记按「站点+影片」持久化，同剧各集共用；runtime 记录本集已跳过的动作。
const vodSkipMarks = ref<VodSkipMarks>({ IntroEnd: 0, OutroStart: 0 })
const vodPlaybackDuration = ref(0)
const vodSkipNotice = ref('')
let vodSkipRuntime: SkipRuntime = { introSkipped: false, outroSkipped: false }
let skipNoticeTimer: ReturnType<typeof setTimeout> | null = null
const preloadPlan = ref<PlaybackPlan | null>(null)
let preloadGeneration = 0
let nextPlaybackToken = 0
const mpvReady = ref(false)
const mpvNeeded = ref(false)
const mpvInstallMode = ref('')
const installMessage = ref('')
const vodSources = ref<SourceRecord[]>([])
const liveSources = ref<SourceRecord[]>([])
const insecureTLSHosts = ref<string[]>([])
const insecureTLSInput = ref('')
const insecureTLSError = ref('')
const sourceHistoryOpen = ref<SourceHistoryState>(SOURCE_HISTORY_CLOSED)
const showVodHistory = computed(() => sourceHistoryOpen.value === 'vod')
const showLiveHistory = computed(() => sourceHistoryOpen.value === 'live')
const showTLSHistory = computed(() => sourceHistoryOpen.value === 'tls')
const vodSourceUrl = ref('')
const liveSourceUrl = ref('')
// 设置页三个「历史」下拉共用一套开合：同一时刻只展开一个，点面板/触发按钮
// 之外的任意位置或按 Esc 全部收起。各管各的会出现多个面板叠在一起、点空白不消失。
function closeSourceHistory() {
  sourceHistoryOpen.value = SOURCE_HISTORY_CLOSED
}
function toggleSourceHistory(kind: SourceHistoryKind) {
  sourceHistoryOpen.value = nextSourceHistory(sourceHistoryOpen.value, kind)
}
const anySourceHistoryOpen = computed(() => sourceHistoryOpen.value !== SOURCE_HISTORY_CLOSED)
function onSourceHistoryDocClick(e: MouseEvent) {
  const el = e.target as Element | null
  if (el?.closest('.history-dropdown, .src-history-toggle')) return
  closeSourceHistory()
}
function onSourceHistoryKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') closeSourceHistory()
}
// 只在有面板打开时监听：监听在本次点击派发结束后才挂上，不会立刻把自己关掉。
watch(anySourceHistoryOpen, (open) => {
  if (open) {
    document.addEventListener('click', onSourceHistoryDocClick)
    document.addEventListener('keydown', onSourceHistoryKeydown)
  } else {
    document.removeEventListener('click', onSourceHistoryDocClick)
    document.removeEventListener('keydown', onSourceHistoryKeydown)
  }
})
const homeHistory = ref<VodHistoryInfo[]>([])
const currentVod = ref<{ site: string; vodID: string } | null>(null)
const currentLibraryPath = ref('')
const pendingSeek = ref(0)
const libraryDirs = ref<LibraryDir[]>([])
const libraryItems = ref<LibraryItem[]>([])
const libraryAddingDir = ref(false)
const libraryNewDir = ref('')
const libraryScanning = ref(false)
const libraryMessage = ref('')
const libraryError = ref('')
const libraryUnavailable = ref<string[]>([])
const libraryThumbPipeline = createLibraryThumbPipeline({
  EnsureThumb: async (path, mtime) => await ShellService.EnsureThumb(path, mtime),
  SaveThumb: async (path, mtime, jpeg) => await ShellService.SaveThumb(path, mtime, bytesToBase64(jpeg)),
  GenerateThumbMpv: async (path, mtime) => await ShellService.GenerateThumbMpv(path, mtime),
}, {
  onPoster: (item) => {
    homeHistory.value = homeHistory.value.map(history =>
      history.Site === 'local' && history.VodID === item.Path
        ? { ...history, VodLogo: item.Poster }
        : history,
    )
  },
})
// 延迟续播目标：进详情时记下上次看的集数与进度，等用户点播放才套用。
const vodResume = ref<{ EpID: string; Progress: number } | null>(null)
// 详情加载中标题：详情请求还在跑时非空，底部提示条显示「正在加载《…》…」，
// 避免 15 秒超时期间页面看起来像卡死。同时兼作并发入口闸门。
const vodDetailLoading = ref('')
// 点播源失效弹窗：详情请求失败（站点连不上 / 超时）时弹出，给出换站搜索的出口。
const vodSourceDead = ref<{ info: VodSourceDeadInfo; origin: VodDetailOrigin } | null>(null)

// ---- 证书过期的一键豁免 ----
// 错误里带 x509 且该主机还没在豁免名单里时，在底部错误条 / 失效弹窗上给一键按钮，
// 免去「复制站点 → 切到设置页 → 粘贴 → 回点播页重试」的长链路。
let tlsRetry: (() => Promise<void>) | null = null
const certExemptHost = computed(() => {
  const host = certErrorHost(errMsg.value)
  return host && !insecureTLSHosts.value.includes(host) ? host : ''
})
const deadCertExemptHost = computed(() => {
  const host = certErrorHost(vodSourceDead.value?.info.message ?? '')
  return host && !insecureTLSHosts.value.includes(host) ? host : ''
})

// exemptCertHost 记住是哪台主机就把哪台加进豁免名单，然后重跑刚才失败的操作。
async function exemptCertHost(host: string) {
  if (!host) return
  try {
    insecureTLSHosts.value = (await ShellService.SetInsecureTLSHost(host, true)) ?? []
    errMsg.value = ''
    vodSourceDead.value = null
    const retry = tlsRetry
    tlsRetry = null
    if (retry) await retry()
  } catch (e) {
    handleError(e)
  }
}
const logs = ref('')
const showLogs = ref(false)
const copyMsg = ref('')
const searchProgress = ref<Progress | null>(null)
const searchThreads = ref(1)
const searchCacheTTL = ref(30)
const showThreads = ref(false)
const showCacheTTL = ref(false)
const showContentCardStyle = ref(false)
const showTheme = ref(false)
const searching = ref(false)
const searchRequest = ref(0)
const activeSearchQuery = ref('')
const completedSearchQuery = ref('')
const activeSearchID = ref(0)
const searchFloorID = ref(0)
const updateInfo = ref<UpdateInfo | null>(null)
const updateMsg = ref('')
const currentVersion = ref('')
const internalVersion = ref('')
const showAbout = ref(false)
const showDisclaimer = ref(false)
const showOpenSource = ref(false)
const showDonations = ref(false)
const donationLeaderboard = ref(normalizeLeaderboard(null))
const donationStatus = ref<DonationStatus>('idle')
const donationViewState = computed(() => donationView(donationStatus.value, donationLeaderboard.value.Donors))
const donationUpdatedText = computed(() => formatUpdatedAt(donationLeaderboard.value.UpdatedAt))
const catsCollapsed = ref(false)
const infoCollapsed = ref(false)

const themeOptions = [
  { id: 'default', label: '默认' },
  { id: 'aurora', label: '多彩渐变' },
  { id: 'wood', label: '木纹' },
  { id: 'ocean', label: '海洋' },
  { id: '8bit', label: '8bit' },
]
const currentTheme = ref('default')
const contentCardStyle = ref<ContentCardStyle>('list')

// 播放设置：设置页展示的三个开关，点播会话协调器后续读取同一份运行时状态。
const playbackSettingsStore = createPlaybackSettings(
  ShellService as unknown as PlaybackSettingsApi,
  (e) => handleError(e),
)
const playbackSettings = playbackSettingsStore.settings

function togglePlaybackSetting(key: PlaybackSettingKey, value: boolean) {
  void playbackSettingsStore.set(key, value)
}

const cardContextMenu = ref<{
  kind: 'history' | 'favorite'
  item: VodHistoryInfo | VodFavoriteInfo
} | null>(null)
const deleteConfirmation = ref<{
  kind: 'history' | 'favorite'
  item: VodHistoryInfo | VodFavoriteInfo
} | null>(null)
let lastProgressSave = 0

const showMpvInstallPrompt = computed(() => shouldShowMpvInstallPrompt(platform.value, mpvReady.value, mpvNeeded.value))

const activeEpisodes = computed(() => (vodDetail.value?.Episodes ?? []).filter(ep => ep.Source === activeSource.value))
const episodePages = computed(() => paginateEpisodes(activeEpisodes.value))
const episodeRanges = computed(() => episodePageRanges(activeEpisodes.value.length))
const visibleEpisodes = computed(() => episodePages.value[episodePage.value] ?? [])
const visibleVodItems = computed(() => vodView.value === 'search' ? vodSearchItems.value : vodListItems.value)
const activePlaybackPlan = computed(() => playbackPlanForMode(mode.value, {
  live: livePlaybackPlan.value,
  vod: vodPlaybackPlan.value,
}, playbackOwner.value ?? undefined))
const livePagePlaybackPlan = computed(() => mode.value === 'live' && playbackOwner.value === 'live' ? livePlaybackPlan.value : null)
const vodPagePlaybackPlan = computed(() => mode.value === 'vod' && vodView.value === 'detail' && playbackOwner.value === 'vod' ? vodPlaybackPlan.value : null)
const showVodNoResults = computed(() => shouldShowVodNoResults(vodQuery.value, completedSearchQuery.value, searching.value, vodSearchItems.value.length))
const libraryPagePlaybackPlan = computed(() => mode.value === 'library' && playbackOwner.value === 'vod' ? vodPlaybackPlan.value : null)

function resetEpisodePage() {
  episodePage.value = 0
  currentEpisodeID.value = ''
}

function selectEpisodePage(page: number) {
  episodePage.value = clampEpisodePage(page, activeEpisodes.value.length)
}

// selectEpisodeSource 切换线路。正在播放时走与自动换源一致的流程：立即播放
// 目标线路的同名当前集并续接进度；没有同名剧集就只提示、不改动当前播放。
async function selectEpisodeSource(source: string) {
  if (source === activeSource.value) return
  const playing = isCurrentPlayback('vod', vodPlaybackToken.value) && currentEpisodeID.value !== ''
  if (!playing) {
    activeSource.value = source
    resetEpisodePage()
    return
  }
  const same = sameNameEpisodeOnSource(vodDetail.value?.Episodes ?? [], source, vodNowPlaying.value)
  if (!same) {
    errMsg.value = `线路「${source}」没有同名剧集，未切换`
    return
  }
  errMsg.value = ''
  try {
    const played = await doPlayEpisode(
      detailSite.value || activeSite.value,
      same.ID,
      same.Name,
      source,
      vodPlaybackPosition.value,
    )
    if (played) await applyPendingSeek()
  } catch (e) {
    if (isCurrentPlayback('vod', vodPlaybackToken.value)) setVodPlaybackError(String(e))
  }
}

function scrollEpisodePages(direction: number) {
  const element = episodePagination.value
  if (!element) return
  element.scrollBy({ left: direction * Math.max(element.clientWidth * 0.75, 160), behavior: 'smooth' })
}

const vodSites = computed(() => sources.value.filter(s => s.Kind === 'vod'))
const vodLines = computed(() => {
  const names: string[] = []
  for (const s of vodSites.value) {
    const ln = s.Line || ''
    if (!names.includes(ln)) names.push(ln)
  }
  return names
})
function sitesOfLine(line: string) {
  return vodSites.value.filter(s => (s.Line || '') === line)
}
const vodLineOptions = computed(() => vodLines.value.map(line => ({ name: line || '默认线路', value: line })))
const vodSiteOptions = computed(() => sitesOfLine(activeLine.value).map(s => ({ name: s.Name, value: s.ID })))
function siteName(site: string) {
  if (!site) return ''
  return sources.value.find(s => s.ID === site)?.Name ?? site
}

// openVodSourceDead 详情请求失败时弹「无法访问点播源」弹窗。错误仍写后端日志，
// 但不进底部红条——站点连不上是常态，不是程序故障。
function openVodSourceDead(site: string, vodTitle: string, origin: VodDetailOrigin, e: unknown) {
  ShellService.LogError(String(e)).catch(() => {})
  vodSourceDead.value = { info: buildVodSourceDeadInfo(siteName(site), vodTitle, e), origin }
}

// 四处内容列表共用 ContentCardList，各自把原始数据归一成 ContentCardItem。
// 数组与源数据一一对应：组件只回传下标，父级用它取回自己的对象。
const homeCardItems = computed<ContentCardItem[]>(() => homeHistory.value.map(h => historyCardItem(
  h.Site + h.VodID,
  h.VodLogo,
  h.VodTitle,
  h.SiteName || h.Site,
  h.EpName,
  fmtProgress(h.Progress),
)))

const favoriteCardItems = computed<ContentCardItem[]>(() => vodFavorites.value.map(f => ({
  key: f.Site + f.VodID,
  logo: f.Logo,
  title: f.Title,
  site: siteName(f.Site) || f.Site,
  detail: f.Group || '',
})))

// 点播条目（列表页与搜索结果共用）。没有站点名时把分类顶到站点位，与列表模式
// 原先的 vodItemSub 输出保持一致；两者都缺时留空，卡片徽标不渲染。
function vodCardItem(it: VodItem): ContentCardItem {
  const site = it.Site ? siteName(it.Site) : ''
  return {
    key: it.ID + (it.Site || ''),
    logo: it.Logo,
    title: it.Title,
    site: site || it.Group || '',
    detail: site ? (it.Group || '') : '',
  }
}

const vodCardItems = computed<ContentCardItem[]>(() => visibleVodItems.value.map(vodCardItem))

// 搜索结果中开头连续「强相关」的条数 = 强弱分界线的落点。排序在每次写入
// vodSearchItems 时完成（强相关在前），这里只数前缀。
const searchStrongCount = computed(() => countLeadingStrong(vodSearchItems.value, activeSearchQuery.value))

// 当前激活分类的筛选组与入口显隐：有非空筛选项才显示筛选按钮。
const activeVodCatObj = computed(() => vodCategories.value.find(c => c.ID === vodActiveCat.value))
const vodFilterGroups = computed(() => availableFilterGroups(activeVodCatObj.value))

async function refresh() {
  try {
    platform.value = await ShellService.Platform()
    playerReady.value = await ShellService.PlayerReady()
    currentVersion.value = await ShellService.CurrentVersion()
    internalVersion.value = await ShellService.InternalVersion()
    await refreshMpvStatus()
    await initializeHomeState(loadLibrary, refreshHome)
  } catch (e) {
    handleError(e)
  }
}

// handleError 统一处理前端错误：回显 + 写入后端日志（使 RuntimeError 进入「查看日志」）。
function handleError(e: unknown) {
  const msg = String(e)
  errMsg.value = msg
  ShellService.LogError(msg).catch(() => {})
}

// notePlaybackFailure 播放失败时的共同处理：如果这次失败是因为缺 mpv，
// 就打开安装提示。
//
// 本地媒体库、HEVC 的 HLS、RTMP 会**直接**路由到 mpv，不经过 Web，因此不会
// 触发 Web→mpv 的降级回调；只靠降级置位的话，这类失败永远不会提示安装 mpv。
function notePlaybackFailure(message: string) {
  if (isMpvUnavailableError(message)) mpvNeeded.value = true
}

// setVodPlaybackError 记下播放失败原因，界面回显之外再写入后端日志。
// 播放失败（尤其是 mpv 报错）此前只活在界面提示里，用户没法把「查看日志」
// 发给我们，只能截图——而这恰恰是排查播放问题时最需要的信息。
function setVodPlaybackError(message: string) {
  vodPlaybackError.value = message
  if (!message) return
  notePlaybackFailure(message)
  ShellService.LogError(message).catch(() => {})
}

// setLivePlaybackError 直播同款：界面回显（播放器下方）+ 写入后端日志。
function setLivePlaybackError(message: string) {
  livePlaybackError.value = message
  if (!message) return
  notePlaybackFailure(message)
  ShellService.LogError(message).catch(() => {})
}

async function openAbout() {
  try { internalVersion.value = await ShellService.InternalVersion() } catch { /* 忽略 */ }
  showAbout.value = true
}

// openDonations 只在用户打开榜单时拉取；失败不弹全局错误，由弹窗正文提示重试，
// 且保留上一次成功的数据，避免回退成空态或丢掉已经看到的榜单。
async function openDonations() {
  showDonations.value = true
  donationStatus.value = 'loading'
  try {
    donationLeaderboard.value = normalizeLeaderboard(await ShellService.GetDonationLeaderboard())
    donationStatus.value = 'ready'
  } catch {
    donationStatus.value = 'failed'
  }
}

// donorAvatarError 首次失败切换到默认头像，默认头像仍失败时隐藏，避免浏览器碎图。
function donorAvatarError(event: Event) {
  const image = event.currentTarget as HTMLImageElement
  if (image.dataset.fallback === 'true') {
    image.hidden = true
    return
  }
  image.dataset.fallback = 'true'
  image.src = DEFAULT_DONOR_AVATAR
}

// openURL 用系统默认浏览器打开外部链接（源码 / 捐助 / 下载新版本）。
function openURL(url: string) {
  Browser.OpenURL(url).catch(() => {})
}

async function refreshMpvStatus() {
  const s = await ShellService.MPVStatus()
  mpvReady.value = s.Available
  mpvInstallMode.value = s.InstallMode
  if (s.Available) mpvNeeded.value = false
}

async function installMpv() {
  errMsg.value = ''; installMessage.value = ''
  try {
    const r = await ShellService.InstallMPV()
    installMessage.value = r.Message
    if (r.Installed) { installMessage.value = ''; await refreshMpvStatus() }
  } catch (e) { handleError(e) }
}

async function recheckMpv() {
  try {
    const s = await ShellService.RefreshMPV()
    mpvReady.value = s.Available
    if (s.Available) installMessage.value = ''
  } catch (e) { handleError(e) }
}

async function switchMode(m: 'home' | 'vod' | 'live' | 'library' | 'search' | 'favorites' | 'settings') {
  if (m !== 'search' && searching.value) await invalidateSearch()
  if (m !== 'live' && activePlayback.value?.scope === 'live') await stopPlayback('live')
  if (m !== mode.value && activePlayback.value?.scope === 'vod') await stopPlayback('vod')
  if (vodView.value === 'detail') currentVod.value = null
  mode.value = m
  if (m === 'vod') {
    vodView.value = 'list'
    vodDetail.value = null
    await refreshVod()
  }
  else if (m === 'live') await reloadGroups()
  else if (m === 'search') {
    vodView.value = 'search'
    vodDetail.value = null
    await loadVodSearchHistory()
  }
  else if (m === 'favorites') {
    vodView.value = 'list'
    vodDetail.value = null
    await loadVodFavorites()
  }
  else if (m === 'home') await refreshHome()
  else if (m === 'library') { await loadLibrary(); await refreshHome() }
  else if (m === 'settings') { await reloadSourceHistory(); await reloadInsecureTLSHosts(); await refreshLogs(); await loadSearchThreads(); await loadSearchCacheTTL(); await playbackSettingsStore.load() }
}

async function refreshHome() {
  try {
    const history = (await ShellService.ListVodHistory()) ?? []
    const posters = new Map(libraryItems.value.map(item => [item.Path, item.Poster]))
    homeHistory.value = history.map(item => {
      const poster = item.Site === 'local' ? posters.get(item.VodID) : ''
      return poster ? { ...item, VodLogo: poster } : item
    })
  } catch (e) { handleError(e) }
}

async function loadLibrary() {
  libraryError.value = ''
  try {
    libraryDirs.value = (await ShellService.ListLibraryDirs()) ?? []
    libraryItems.value = (await ShellService.ListLibrary()) ?? []
    void libraryThumbPipeline.ensureAll(libraryItems.value)
  } catch (e) {
    libraryError.value = String(e)
    handleError(e)
  }
}

async function addLibraryDir() {
  libraryAddingDir.value = true
  libraryError.value = ''
}

async function confirmLibraryDir() {
  const path = libraryNewDir.value.trim()
  if (!path) return
  try {
    await ShellService.AddLibraryDir(path)
    libraryNewDir.value = ''
    libraryAddingDir.value = false
    await loadLibrary()
  } catch (e) {
    libraryError.value = String(e)
    handleError(e)
  }
}

// 走各平台原生目录选择器（Windows 资源管理器 / macOS NSOpenPanel / Linux GTK），
// 选完填入输入框：与手动录入殊途同归走 confirmLibraryDir，两种方式并存。
async function browseLibraryDir() {
  const picked = await Dialogs.OpenFile({
    CanChooseDirectories: true,
    CanChooseFiles: false,
    AllowsMultipleSelection: false,
    Title: '选择媒体目录',
  })
  if (picked) libraryNewDir.value = picked
}

async function removeLibraryDir(path: string) {
  try {
    await ShellService.RemoveLibraryDir(path)
    await loadLibrary()
  } catch (e) {
    libraryError.value = String(e)
    handleError(e)
  }
}

async function rescanLibrary() {
  if (libraryScanning.value) return
  libraryScanning.value = true
  libraryError.value = ''
  libraryMessage.value = ''
  try {
    const result = await ShellService.RescanLibrary()
    libraryUnavailable.value = result.Unavailable ?? []
    libraryMessage.value = `扫描完成：新增 ${result.Added}，移除 ${result.Removed}`
    await loadLibrary()
  } catch (e) {
    libraryError.value = String(e)
    handleError(e)
  } finally {
    libraryScanning.value = false
  }
}

function libraryProgress(path: string) {
  return homeHistory.value.find(h => h.Site === 'local' && h.VodID === path)
}

async function loadVodSearchHistory() {
  try { vodSearchHistory.value = (await ShellService.ListVodSearchHistory()) ?? [] } catch (e) { handleError(e) }
}

async function loadVodFavorites() {
  try { vodFavorites.value = (await ShellService.ListVodFavorites()) ?? [] } catch (e) { handleError(e) }
}

async function deleteHomeHistory(h: VodHistoryInfo) {
  try {
    await ShellService.DeleteVodHistory(h.Site, h.VodID)
    homeHistory.value = removeVodHistory(homeHistory.value, h.Site, h.VodID)
  } catch (e) { handleError(e) }
}

async function deleteVodSearchHistory(query: string) {
  try {
    await ShellService.DeleteVodSearchHistory(query)
    vodSearchHistory.value = removeVodSearchHistory(vodSearchHistory.value, query)
  } catch (e) { handleError(e) }
}

async function useVodSearchHistory(query: string) {
  vodQuery.value = query
  searchHistoryExpanded.value = false
  await vodSearch()
}

// 下拉框与外显的历史区同宽同起点：宽度就是内联区当前的可见宽度，
// 末尾那个被裁掉一半的历史词也算在内。展开和窗口缩放时重算。
function syncSearchHistoryDropdown() {
  const box = searchHistoryInline.value
  if (!box) return
  searchHistoryDropdownStyle.value = {
    left: `${box.offsetLeft}px`,
    right: 'auto',
    width: `${box.clientWidth}px`,
  }
}

function syncSearchHistoryDropdownOnResize() {
  if (searchHistoryExpanded.value) syncSearchHistoryDropdown()
}

// 展开前先量一次，避免下拉框先按整行宽度渲染一帧再收窄。
function toggleSearchHistory() {
  if (!searchHistoryExpanded.value) syncSearchHistoryDropdown()
  searchHistoryExpanded.value = !searchHistoryExpanded.value
}

// 与设置页历史下拉同款交互：展开后点下拉框/箭头之外任意位置或按 Esc 收起。
function onSearchHistoryDocClick(e: MouseEvent) {
  const el = e.target as Element | null
  if (el?.closest('.history-dropdown, .search-history-toggle')) return
  searchHistoryExpanded.value = false
}
function onSearchHistoryKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') searchHistoryExpanded.value = false
}
// 只在展开时监听：监听在本次点击派发结束后才挂上，不会立刻把自己关掉。
watch(searchHistoryExpanded, (open) => {
  if (open) {
    document.addEventListener('click', onSearchHistoryDocClick)
    document.addEventListener('keydown', onSearchHistoryKeydown)
  } else {
    document.removeEventListener('click', onSearchHistoryDocClick)
    document.removeEventListener('keydown', onSearchHistoryKeydown)
  }
})

async function deleteVodFavorite(favorite: VodFavoriteInfo) {
  try {
    await ShellService.RemoveVodFavorite(favorite.Site, favorite.VodID)
    vodFavorites.value = removeVodFavorite(vodFavorites.value, favorite.Site, favorite.VodID)
    if (currentVod.value?.site === favorite.Site && currentVod.value.vodID === favorite.VodID) vodFavorited.value = false
  } catch (e) { handleError(e) }
}

function openCardContextMenu(kind: 'history' | 'favorite', item: VodHistoryInfo | VodFavoriteInfo, event: MouseEvent) {
  if (contentCardStyle.value !== 'grid') return
  event.preventDefault()
  cardContextMenu.value = { kind, item }
}

function closeCardContextMenu() {
  cardContextMenu.value = null
}

// activeDeleteKey 是当前展开了删除遮罩的条目 key。原先按对象身份比较，改成按 key
// 是因为列表交给 ContentCardList 渲染后，父级拿到的是下标而不是原对象引用。
const activeDeleteKey = computed(() => {
  const menu = cardContextMenu.value
  return menu ? menu.item.Site + menu.item.VodID : null
})

function requestDeleteContextCard() {
  if (!cardContextMenu.value) return
  deleteConfirmation.value = cardContextMenu.value
  cardContextMenu.value = null
}

function closeDeleteConfirmation() {
  deleteConfirmation.value = null
}

function handleCardContextMenuKeydown(event: KeyboardEvent) {
  if (event.key !== 'Escape') return
  closeCardContextMenu()
  closeDeleteConfirmation()
}

async function confirmDeleteContextCard() {
  const target = deleteConfirmation.value
  closeDeleteConfirmation()
  if (!target) return
  if (target.kind === 'history') {
    await deleteHomeHistory(target.item as VodHistoryInfo)
  } else {
    await deleteVodFavorite(target.item as VodFavoriteInfo)
  }
}

async function toggleVodFavorite() {
  const detail = vodDetail.value
  const site = detailSite.value || activeSite.value
  if (!detail || !site) return
  try {
    if (vodFavorited.value) {
      await ShellService.RemoveVodFavorite(site, detail.ID)
      vodFavorited.value = false
      vodFavorites.value = removeVodFavorite(vodFavorites.value, site, detail.ID)
    } else {
      await ShellService.AddVodFavorite(site, detail.ID, detail.Title, detail.Logo, detail.Group)
      vodFavorited.value = true
      await loadVodFavorites()
    }
  } catch (e) { handleError(e) }
}

function fmtProgress(sec: number) {
  if (sec <= 0) return ''
  const m = Math.floor(sec / 60)
  const s = Math.floor(sec % 60)
  return m > 0 ? `${m}分${s}秒` : `${s}秒`
}

async function resumeVod(h: VodHistoryInfo) {
  errMsg.value = ''
  if (h.Site === 'local') {
    await switchMode('library')
    await playLibraryItem(h.VodID)
    return
  }
  if (vodDetailLoading.value) return // 上一个详情请求还没回，忽略连点
  vodSourceDead.value = null
  vodDetailLoading.value = h.VodTitle
  try {
    await stopPlayback('live')
    mode.value = 'vod'
    await loadSources()
    activeSite.value = h.Site
    detailSite.value = h.Site
    vodDetailOrigin.value = 'home'
    vodView.value = 'detail'
    vodResume.value = null
    // 先清空上一条记录留下的详情，加载期间与失败后都不残留旧内容。
    vodDetail.value = null
    const d = await ShellService.VodDetail(h.Site, h.VodID)
    d.Description = DOMPurify.sanitize(d.Description)
    vodDetail.value = d
    await applyVodResume(h)
  } catch (e) {
    if (certErrorHost(String(e))) tlsRetry = () => resumeVod(h)
    openVodSourceDead(h.Site, h.VodTitle, 'home', e)
  } finally {
    vodDetailLoading.value = ''
  }
}

async function playLibraryItem(path: string) {
  errMsg.value = ''
  await stopPlayback('live')
  const token = beginPlayback('vod')
  vodPlaybackPlan.value = null
  vodPlaybackToken.value = 0
  vodPlaybackStatus.value = 'preparing'
  vodPlaybackError.value = ''
  currentVod.value = null
  currentLibraryPath.value = path
  lastProgressSave = 0
  const history = libraryProgress(path)
  pendingSeek.value = history?.Progress ?? 0
  vodNowPlaying.value = libraryItems.value.find(item => item.Path === path)?.Name ?? path
  try {
    const plan = await ShellService.PrepareLibrary(path) as unknown as PlaybackPlan
    if (!isCurrentPlayback('vod', token)) { await pauseStalePlayback(token); return }
    vodPlaybackPlan.value = plan
    vodPlaybackToken.value = token
    vodPlaybackStatus.value = 'playing'
    await ShellService.RecordLibraryProgress(path, pendingSeek.value, history?.Duration ?? 0)
    await refreshHome()
  } catch (e) {
    if (isCurrentPlayback('vod', token)) {
      vodPlaybackPlan.value = null
      vodPlaybackToken.value = 0
      vodPlaybackStatus.value = 'error'
      setVodPlaybackError(String(e))
    }
  }
}

// applyPendingSeek 给 mpv 后端补一次定位（网页播放器由 PlaybackView 的 seek-to 自行消费）。
async function applyPendingSeek() {
  if (pendingSeek.value > 0 && vodPlaybackPlan.value?.Backend === 'mpv') {
    await ShellService.Seek(pendingSeek.value)
  }
}

// applyVodResume 按一条点播观看记录立即续播（首页「继续观看」用）：优先历史线路，否则首条可用线路。
// 需在详情已加载后调用；无集数记录时仅切换线路、不自动播放。
async function applyVodResume(h: VodHistoryInfo) {
  const view = vodResumeView(vodDetail.value, h)
  activeSource.value = view.source
  resetEpisodePage()
  currentEpisodeID.value = view.episodeID
  episodePage.value = view.page
  if (h.EpID) {
    pendingSeek.value = h.Progress
    const played = await doPlayEpisode(h.Site, h.EpID, h.EpName, view.source, h.Progress)
    if (played) await applyPendingSeek()
  }
}

// prepareVodResume 收藏页进详情用：切到上次线路、翻到那集所在页并记下续播目标，但不自动开播。
// 用户点某一集时才由 playEpisode 套用这里的进度。
async function prepareVodResume(site: string, vodID: string) {
  try {
    const h = await ShellService.GetVodHistory(site, vodID)
    if (!h || !h.VodID || !h.EpID) return
    const view = vodResumeView(vodDetail.value, h)
    activeSource.value = view.source || activeSource.value
    resetEpisodePage()
    currentEpisodeID.value = view.episodeID
    episodePage.value = view.page
    vodResume.value = { EpID: h.EpID, Progress: h.Progress }
  } catch (e) { handleError(e) }
}

// ---- 设置：源管理 ----
async function reloadSourceHistory() {
  try {
    const all = (await ShellService.ListSources()) ?? []
    vodSources.value = all.filter(s => s.Kind === 'vod')
    liveSources.value = all.filter(s => s.Kind === 'live')
    vodSourceUrl.value = vodSources.value[0]?.Ref ?? ''
    liveSourceUrl.value = liveSources.value[0]?.Ref ?? ''
  } catch (e) { handleError(e) }
}

// ---- 设置：证书豁免 ----
// 只有显式加入列表的主机才会在证书校验失败后降级重试；默认仍然严格校验。
async function reloadInsecureTLSHosts() {
  try {
    insecureTLSHosts.value = (await ShellService.ListInsecureTLSHosts()) ?? []
  } catch (e) { handleError(e) }
}

async function addInsecureTLSHost() {
  const host = insecureTLSInput.value.trim()
  if (!host) return
  insecureTLSError.value = ''
  try {
    insecureTLSHosts.value = (await ShellService.SetInsecureTLSHost(host, true)) ?? []
    insecureTLSInput.value = ''
    // 添加即展开已豁免列表：用户马上能看到刚加进去的站点，不用再点一次。
    sourceHistoryOpen.value = 'tls'
  } catch (e) {
    insecureTLSError.value = String(e)
  }
}

async function removeInsecureTLSHost(host: string) {
  insecureTLSError.value = ''
  try {
    insecureTLSHosts.value = (await ShellService.SetInsecureTLSHost(host, false)) ?? []
  } catch (e) {
    insecureTLSError.value = String(e)
  }
}

async function importVodSource() {
  const ref = vodSourceUrl.value.trim()
  if (!ref || importing.value) return
  errMsg.value = ''; importSummary.value = ''; importProgress.value = null
  importingKind.value = 'vod'
  try {
    const r = await ShellService.ImportVodSource(ref)
    importSummary.value = `点播源导入成功：${r.Sites} 个站点`
    await reloadSourceHistory()
    activeSite.value = ''
    await refreshVod()
  } catch (e) {
    if (certErrorHost(String(e))) tlsRetry = importVodSource
    handleError(e)
  }
  finally { importingKind.value = ''; importProgress.value = null }
}

async function importLiveSource() {
  const ref = liveSourceUrl.value.trim()
  if (!ref || importing.value) return
  errMsg.value = ''; importSummary.value = ''; importProgress.value = null
  importingKind.value = 'live'
  try {
    const r = await ShellService.ImportLiveSource(ref)
    importSummary.value = r.Channels > 0 ? `直播源导入成功：${r.Channels} 频道` : `直播源导入成功：${r.LiveSources} 个源`
    await reloadSourceHistory()
  } catch (e) {
    if (certErrorHost(String(e))) tlsRetry = importLiveSource
    handleError(e)
  }
  finally { importingKind.value = ''; importProgress.value = null }
}

async function reimportSource(kind: string, ref: string) {
  if (kind === 'vod') { vodSourceUrl.value = ref; await importVodSource() }
  else { liveSourceUrl.value = ref; await importLiveSource() }
  closeSourceHistory()
}

async function deleteSource(kind: string, ref: string) {
  try {
    await ShellService.DeleteSource(kind, ref)
    await reloadSourceHistory()
  } catch (e) { handleError(e) }
}

async function reloadGroups() {
  groups.value = ['*', ...((await ShellService.Groups()) ?? [])]
  await reloadChannels()
}

async function reloadChannels() {
  channels.value = (await ShellService.Channels(activeGroup.value === '*' ? '' : activeGroup.value, 0)) ?? []
}

async function doSearch() {
  if (!query.value) { await reloadChannels(); return }
  channels.value = (await ShellService.Search(query.value)) ?? []
}

async function loadLive() {
  errMsg.value = ''; importProgress.value = null
  try {
    const n = await ShellService.LoadLive()
    if (n === 0) importSummary.value = '没有可用的直播频道'
    await reloadGroups()
  } catch (e) { handleError(e) }
}

async function play(c: ChannelInfo) {
  errMsg.value = ''
  currentVod.value = null
  const token = beginPlayback('live')
  livePlaybackPlan.value = null
  livePlaybackToken.value = 0
  livePlaybackStatus.value = 'preparing'
  livePlaybackError.value = ''
  liveNowPlaying.value = c.Name
  // 切频道反馈走瞬态 toast（不再常驻播放器上方）；并高亮左侧该频道所属分类，
  // 抵消频道列表去掉分类名后丢失的归属信息。列表内容保持不变，只移动高亮。
  flashLiveToast(`正在切换频道：${c.Name}`)
  if (c.Group && groups.value.includes(c.Group)) activeGroup.value = c.Group
  try {
    const plan = await ShellService.PrepareChannelWithToken(c.ID, token) as unknown as PlaybackPlan
    if (!isCurrentPlayback('live', token)) { await pauseStalePlayback(token); return }
    livePlaybackPlan.value = plan
    livePlaybackToken.value = token
    livePlaybackStatus.value = 'playing'
  } catch (e) {
    if (isCurrentPlayback('live', token)) {
      livePlaybackPlan.value = null
      livePlaybackToken.value = 0
      livePlaybackStatus.value = 'error'
      setLivePlaybackError(String(e))
    }
  }
}

async function toggleFav(c: ChannelInfo) {
  try {
    if (c.Favorited) await ShellService.RemoveFavorite(c.ID)
    else await ShellService.AddFavorite(c.ID)
    c.Favorited = !c.Favorited
    favorites.value = (await ShellService.ListFavorites()) ?? []
  } catch (e) { handleError(e) }
}

async function loadFavorites() {
  favorites.value = (await ShellService.ListFavorites()) ?? []
  // 收藏作为「分类」：点按后右侧频道列表切换为已收藏频道，并高亮「收藏」。
  channels.value = [...favorites.value]
  activeGroup.value = '__fav__'
}

async function loadSources() {
  sources.value = (await ShellService.Sources()) ?? []
  const last = activeSite.value || await ShellService.LastVodSite()
  const selection = resolveVodSelection(vodSites.value, last)
  activeSite.value = selection.site
  activeLine.value = selection.line
}

async function refreshVod() {
  await loadSources()
  if (activeSite.value) await reloadVodCategories()
}

async function selectLine(line: string) {
  activeLine.value = line
  const first = sitesOfLine(line)[0]
  if (first) {
    activeSite.value = first.ID
    vodDetail.value = null
    vodView.value = 'list'
    vodPage.value = 0
    await reloadVodCategories()
    await ShellService.SetLastVodSite(first.ID)
  }
}

async function selectSite(id: string) {
  activeSite.value = id
  vodDetail.value = null
  vodView.value = 'list'
  vodPage.value = 0
  resetVodFilter()
  await reloadVodCategories()
  await ShellService.SetLastVodSite(id)
}

async function reloadVodCategories() {
  const request = nextVodCategoryRequest(vodCategoryRequest)
  vodCategoryRequest = request
  vodCategoryLoading.value = true
  vodCategoryError.value = ''
  // 重新拉取就是一次新的尝试：上一轮留在底部错误条里的提示与一键豁免按钮一并清掉。
  errMsg.value = ''
  vodCategories.value = []
  vodActiveCat.value = ''
  // 换站点/线路/重新导入都会走到这里：筛选值是站点专属的，必须一并清空，
  // 否则会把旧站点的维度 key 发给新站点（CMS 可能直接返回空列表）。
  resetVodFilter()
  resetVodListState()
  try {
    const categories = (await ShellService.VodCategories(activeSite.value)) ?? []
    if (!isCurrentVodCategoryRequest(request, vodCategoryRequest)) return
    vodCategories.value = categories
    vodActiveCat.value = categories[0]?.ID ?? ''
    if (vodActiveCat.value) {
      await reloadVodList()
    } else {
      // 站点一个分类都没有：没有可滚动内容，直接按「已到底」处理，显示分割线。
      vodListEnd.value = true
      vodListAtBottom.value = true
    }
  } catch (e) {
    if (isCurrentVodCategoryRequest(request, vodCategoryRequest)) {
      vodCategoryError.value = String(e)
      if (certErrorHost(String(e))) tlsRetry = reloadVodCategories
      handleError(e)
    }
  } finally {
    if (isCurrentVodCategoryRequest(request, vodCategoryRequest)) vodCategoryLoading.value = false
  }
}

function resetVodListState() {
  vodListRequest++
  vodListLoading.value = false
  vodPage.value = 0
  vodListItems.value = []
  vodHasMore.value = false
  vodListEnd.value = false
  vodListAtBottom.value = false
}

async function reloadVodList(reset = true) {
  if (!activeSite.value || !vodActiveCat.value) return
  if (reset) resetVodListState()
  else if (vodListLoading.value) return
  const request = ++vodListRequest
  const page = nextVodPage(vodPage.value)
  vodListLoading.value = true
  try {
    const result = await ShellService.VodListFiltered(activeSite.value, vodActiveCat.value, page, vodFilterActive.value) as VodListPage
    if (request !== vodListRequest) return
    const items = result?.Items ?? []
    const previousCount = vodListItems.value.length
    vodListItems.value = reset ? items : appendVodItems(vodListItems.value, items)
    const addedCount = reset ? items.length : vodListItems.value.length - previousCount
    vodPage.value = result?.Page > 0 ? result.Page : page
    vodHasMore.value = hasNextVodPage(result, addedCount)
    vodListEnd.value = !vodHasMore.value
    // 追加/换页后旧位置不再算最底：先立即置 false 避免分割线闪一下，
    // DOM 更新后按实际滚动位置重新量取。
    vodListAtBottom.value = false
    void nextTick(() => { vodListAtBottom.value = vodListRef.value?.isAtBottom() ?? false })
  } catch (e) {
    if (request === vodListRequest) {
      vodListEnd.value = false
      if (certErrorHost(String(e))) tlsRetry = () => reloadVodList(reset)
      handleError(e)
    }
  } finally {
    if (request === vodListRequest) vodListLoading.value = false
  }
}

async function loadNextVodPage() {
  if (!vodHasMore.value || vodListLoading.value) return
  await reloadVodList(false)
}

// 分割线跟随真实滚动位置：滑到最底才显示，往回滚立刻隐藏。
function onVodListScroll(atBottom: boolean) {
  vodListAtBottom.value = atBottom
}

function onVodListWheel(event: WheelEvent) {
  if (event.deltaY <= 0 || !vodHasMore.value || vodListLoading.value) return
  const list = event.currentTarget as HTMLElement
  if (list.scrollTop + list.clientHeight < list.scrollHeight - 2) return
  event.preventDefault()
  void loadNextVodPage()
}

function scrollVodListTop() {
  vodListRef.value?.scrollToTop()
}

async function selectVodCategory(id: string) {
  if (id === vodActiveCat.value && vodListItems.value.length > 0) return
  vodActiveCat.value = id
  resetVodFilter()
  await reloadVodList()
}

// 打开筛选弹层：以当前已应用值为基础回显，缺的维度补默认选择。
async function openVodFilter() {
  if (!vodFilterGroups.value.length) return
  vodFilterDraft.value = { ...initialSelections(vodFilterGroups.value), ...(vodFilterActive.value ?? {}) }
  vodFilterOpen.value = true
  await nextTick()
  vodFilterCard.value?.focus()
}

// 关闭筛选弹层并把焦点还给触发按钮（键盘用户不丢失位置）。
function closeVodFilter() {
  vodFilterOpen.value = false
  vodFilterToggle.value?.focus()
}

// 应用筛选：写入 active、关弹层、重拉第 1 页。
// 这里传整份选择（含空值「全部」），与 TVBox 一致：脚本能区分
// 「用户选了全部」和「没有筛选」——后者 extend 里根本没有该键。
function applyVodFilter() {
  vodFilterActive.value = appliedFilter(vodFilterDraft.value)
  closeVodFilter()
  resetVodListState()
  void reloadVodList()
}

// 切分类/切站点清空筛选选择与已应用值。
function resetVodFilter() {
  vodFilterActive.value = null
  vodFilterDraft.value = {}
  vodFilterOpen.value = false
}

// preserveItems 为 true 时不清空现有列表：详情返回且缓存过期时用旧列表占位，
// 新结果到达后再替换，避免列表闪空、滚动位置跳到顶部。
// flushPendingSearchResults 把积压的渐进搜索结果合并渲染：批量站点秒回时，
// 逐事件排序+重渲染会占死事件循环（进度数字也变卡），这里压成 120ms 一批。
function flushPendingSearchResults() {
  searchResultTimer = null
  if (!searchResultPending.length) return
  const batch = searchResultPending
  searchResultPending = []
  vodSearchItems.value = sortVodSearchResults([...vodSearchItems.value, ...batch], activeSearchQuery.value)
  vodSearchCache.value = createVodSearchCache(activeSearchQuery.value, vodSearchItems.value, Date.now(), searchCacheTTL.value * 60 * 1000)
}

async function vodSearch(preserveItems = false) {
  const searchQuery = vodQuery.value.trim()
  const request = nextVodSearchRequest(searchRequest.value)
  searchRequest.value = request
  activeSearchQuery.value = searchQuery
  completedSearchQuery.value = ''
  searchFloorID.value = activeSearchID.value
  activeSearchID.value = 0
  // 新会话：清掉上一轮积压的渐进结果，避免旧的 flush 把过期数据写进新列表。
  if (searchResultTimer !== null) {
    clearTimeout(searchResultTimer)
    searchResultTimer = null
  }
  searchResultPending = []
  if (vodView.value === 'detail') await stopPlayback('vod')
  searchProgress.value = null
  if (!searchQuery) {
    searching.value = false
    try { await ShellService.CancelSearch() } catch { /* 忽略 */ }
    vodSearchItems.value = []
    vodSearchCache.value = null
    return
  }
  searching.value = true
  currentVod.value = null
  mode.value = 'search'
  vodView.value = 'search'
  vodDetail.value = null
  searchSelectedIndex.value = -1 // 新搜索会话：清掉上次的返回定位
  searchScrollTop.value = 0
  if (!preserveItems) vodSearchItems.value = []
  void ShellService.RecordVodSearch(searchQuery).then(() => {
    vodSearchHistory.value = upsertVodSearchHistory(vodSearchHistory.value, searchQuery)
  }).catch(() => {})
  try {
    const items = (await ShellService.VodSearchAllWithToken(searchQuery, request)) ?? []
    if (searchRequest.value !== request || activeSearchQuery.value !== searchQuery) return
    // 站点后端模糊搜索会混入弱相关结果；按相关度稳定排序，强相关整体在前。
    vodSearchItems.value = sortVodSearchResults(items, searchQuery)
    // 缓存排序后的列表：详情页返回恢复时保持强相关在前的顺序与分界线一致。
    vodSearchCache.value = createVodSearchCache(searchQuery, vodSearchItems.value, Date.now(), searchCacheTTL.value * 60 * 1000)
    completedSearchQuery.value = searchQuery
  } catch (e) {
    if (searchRequest.value === request) handleError(e)
  }
  finally {
    flushPendingSearchResults()
    if (searchRequest.value === request) searching.value = false
  }
}

async function cancelSearch() {
  await invalidateSearch()
  vodSearchCache.value = createVodSearchCache(activeSearchQuery.value, vodSearchItems.value, Date.now(), searchCacheTTL.value * 60 * 1000)
}

async function invalidateSearch() {
  searchRequest.value = nextVodSearchRequest(searchRequest.value)
  activeSearchID.value = 0
  searching.value = false
  if (searchResultTimer !== null) {
    clearTimeout(searchResultTimer)
    searchResultTimer = null
  }
  searchResultPending = []
  try { await ShellService.CancelSearch() } catch { /* 忽略 */ }
}

async function openVodDetail(item: VodItem) {
  errMsg.value = ''
  vodResume.value = null
  if (vodDetailLoading.value) return // 上一个详情请求还没回，忽略连点
  // 站点与来源在 try 外先定好：失败分支要靠它弹失效弹窗。
  const site = item.Site || activeSite.value
  const origin: VodDetailOrigin = mode.value === 'favorites'
    ? 'favorites'
    : mode.value === 'search' || vodView.value === 'search' ? 'search' : 'list'
  vodDetailOrigin.value = origin
  // 从搜索结果进详情：记下选中条目与滚动偏移，返回时原样恢复。
  // 必须在任何 await 之前取（后面 cancelSearch 会动搜索结果区）。
  if (origin === 'search') {
    searchSelectedIndex.value = vodSearchItems.value.indexOf(item)
    searchScrollTop.value = searchListRef.value?.getScrollTop() ?? 0
  }
  vodSourceDead.value = null
  vodDetailLoading.value = item.Title
  // 清掉上一条留下的详情，失败后 openVodFavorite 的 `!vodDetail.value` 守卫才靠得住。
  vodDetail.value = null
  try {
    if (searching.value) await cancelSearch()
    detailSite.value = site
    const d = await ShellService.VodDetail(site, item.ID)
    d.Description = DOMPurify.sanitize(d.Description)
    vodDetail.value = d
    mode.value = 'vod'
    vodView.value = 'detail'
    activeSource.value = d.Sources?.[0] ?? ''
    resetEpisodePage()
    vodFavorited.value = await ShellService.IsVodFavorite(site, d.ID)
  } catch (e) {
    if (certErrorHost(String(e))) tlsRetry = () => openVodDetail(item)
    openVodSourceDead(site, item.Title, origin, e)
  } finally {
    vodDetailLoading.value = ''
  }
}

async function openVodFavorite(favorite: VodFavoriteInfo) {
  await openVodDetail({
    ID: favorite.VodID,
    Title: favorite.Title,
    Logo: favorite.Logo,
    Group: favorite.Group,
    Site: favorite.Site,
  })
  if (!vodDetail.value) return // openVodDetail 内部已 handleError 且不重抛，守卫失败加载
  await prepareVodResume(favorite.Site, favorite.VodID)
}

// vodSourceDeadSearch 关掉失效弹窗，把剧名填进搜索框并发起全站搜索，
// 让用户换一个能播的站点（搜索页本身就在所有站点里查）。
function vodSourceDeadSearch() {
  vodQuery.value = vodSourceDead.value?.info.vodTitle ?? ''
  vodSourceDead.value = null
  void vodSearch()
}

// vodSourceDeadBack 关掉失效弹窗：从首页记录进来的，详情加载前已经切到详情页，
// 需要回首页；收藏/搜索/列表路径在详情落地前没离开原页面，关掉弹窗即可。
async function vodSourceDeadBack() {
  const origin = vodSourceDead.value?.origin ?? 'list'
  vodSourceDead.value = null
  if (vodSourceDeadBackTarget(origin) !== 'home') return
  vodDetailOrigin.value = 'home'
  await backFromVodDetail()
}

// restoreSearchScroll 把搜索结果列表还原成进详情前的现场：优先按滚动偏移，
// 偏移为 0（列表本来就在顶部，或没记到）时按选中条目居中兜底。
function restoreSearchScroll() {
  const index = searchSelectedIndex.value
  const top = searchScrollTop.value
  if (index < 0 && top <= 0) return
  if (top > 0) searchListRef.value?.restoreScroll(top, index)
  else searchListRef.value?.scrollToIndex(index)
}

async function backFromVodDetail() {
  const target = vodBackTarget(vodDetailOrigin.value)
  await stopPlayback('vod')
  currentVod.value = null
  vodDetail.value = null
  vodResume.value = null
  if (target === 'home') {
    mode.value = 'home'
    await refreshHome()
    return
  }
  if (target === 'search') {
    const cached = vodSearchCache.value
    if (cached) {
      // 无论缓存是否过期，先拿上一次的结果占位并滚回上次选中的影片，
      // 避免返回时列表闪空、跳到顶部。缓存仍有效就直接用，过期则后台静默刷新。
      vodQuery.value = cached.query
      vodSearchItems.value = [...cached.items]
      mode.value = 'search'
      vodView.value = 'search'
      await nextTick()
      restoreSearchScroll()
      if (isVodSearchCacheValid(cached)) return
      await vodSearch(true)
      await nextTick()
      restoreSearchScroll()
      return
    }
    vodQuery.value = vodSearchQueryForReturn(vodSearchCache.value, vodQuery.value.trim())
    await vodSearch()
    return
  }
  if (target === 'favorites') {
    mode.value = 'favorites'
    await loadVodFavorites()
    return
  }
  vodView.value = 'list'
}

async function backFromVodSearch() {
  if (searching.value) {
    await invalidateSearch()
  }
  vodDetail.value = null
  await switchMode('vod')
}

async function doPlayEpisode(site: string, epID: string, epName: string, source: string, seekSeconds = 0, automated = false) {
  await stopPlayback('live')
  // 新一次点播播放：重置自动任务代际、已尝试线路与健康计时，并取消旧预载。
  // 自动化发起的播放（换源/自动切集）不重置 attempted——否则换源循环每次都被
  // 清空、永远到不了「全部线路尝试完」的终止点（表现为无限自动换源）。
  if (!automated) vodAutomation.beginSession()
  void releasePreload()
  const token = beginPlayback('vod')
  vodPlayerLoading.value = true
  // 切集/换源时不预先清空播放计划：清空会卸载 <video>，导致全屏被中断、画面黑屏，
  // 新流就绪后还得用户手动点一次播放。新计划就绪后直接替换；失败时下面的 catch 会清空。
  if (vodPlaybackPlan.value?.Backend !== 'web') vodPlaybackPlan.value = null
  vodPlaybackToken.value = 0
  vodPlaybackStatus.value = 'preparing'
  vodPlaybackError.value = ''
  vodNowPlaying.value = epName
  vodPlaybackPosition.value = seekSeconds
  vodPlaybackDuration.value = 0
  vodSkipRuntime = { introSkipped: false, outroSkipped: false }
  pendingSeek.value = seekSeconds
  activeSource.value = source
  void loadVodSkipMarks(site)
  let plan: PlaybackPlan
  try {
    plan = await ShellService.PrepareVodWithToken(site, epID, token) as unknown as PlaybackPlan
  } catch (e) {
    if (isCurrentPlayback('vod', token)) {
      vodPlaybackPlan.value = null
      vodPlaybackToken.value = 0
      vodPlayerLoading.value = false
      vodPlaybackStatus.value = 'error'
      // 播放失败只在播放器下方呈现，不再 rethrow 弹顶部全局横幅。
      setVodPlaybackError(String(e))
      // 这条线路在准备阶段就起不来（例如指向平台页面）：与播放中出错一致，
      // 自动换下一个同名剧集；自动化发起的尝试由 switchSource 自己续着走。
      if (!automated) vodAutomation.prepareFailed(token)
    }
    return false
  }
  if (!isCurrentPlayback('vod', token)) { await pauseStalePlayback(token); return false }
  vodPlaybackPlan.value = plan
  vodPlaybackToken.value = token
  vodPlaybackStatus.value = 'playing'
  currentEpisodeID.value = epID
  episodePage.value = episodePageIndex(activeEpisodes.value, epID)
  if (vodDetail.value) {
    currentVod.value = { site, vodID: vodDetail.value.ID }
    await ShellService.RecordVodHistory(site, vodDetail.value.ID, vodDetail.value.Title, vodDetail.value.Logo, epID, epName, source)
  }
  vodAutomation.armHealth(token)
  void schedulePreload(token, site, epID, source)
  return true
}

async function playEpisode(ep: EpisodeInfo) {
  errMsg.value = ''
  const seekTo = pickResumeSeek(vodResume.value, ep.ID) // 命中上次那集→从原进度续播
  if (seekTo > 0) vodResume.value = null
  pendingSeek.value = seekTo
  try {
    const played = await doPlayEpisode(detailSite.value || activeSite.value, ep.ID, ep.Name, ep.Source, seekTo)
    if (played) await applyPendingSeek()
  } catch (e) {
    if (isCurrentPlayback('vod', vodPlaybackToken.value)) setVodPlaybackError(String(e))
  }
}

async function fallbackToMpv(scope: PlaybackScope, id: string, token: number, position: number) {
  mpvNeeded.value = true
  if (scope === 'live') {
    livePlaybackStatus.value = 'preparing'
    livePlaybackError.value = ''
  } else {
    vodPlaybackStatus.value = 'preparing'
    vodPlaybackError.value = ''
  }
  try {
    // 直播从头接流（position 传给 mpv 会退化成一次无意义 seek）；点播从已看位置续播，
    // 并取历史续播目标的较大值——网页播放器若在到达续播点前就失败，不能让进度回零。
    const start = scope === 'live' ? 0 : Math.max(position, pendingSeek.value)
    const applied = await resolvePlaybackFallback(
      scope,
      async () => await ShellService.FallbackToMPVWithToken(id, token, start) as unknown as PlaybackPlan,
      () => isCurrentPlayback(scope, token) &&
        (scope === 'live' ? mode.value === 'live' : (mode.value === 'vod' && vodView.value === 'detail') || mode.value === 'library'),
      (target, plan) => {
        if (target === 'live') {
          livePlaybackPlan.value = plan
          livePlaybackStatus.value = 'playing'
        } else {
          vodPlaybackPlan.value = plan
          vodPlaybackStatus.value = 'playing'
        }
      },
    )
    if (!applied) await pauseStalePlayback(token)
    else {
      try { await refreshMpvStatus() } catch { /* 播放已回退，状态检测失败不影响播放 */ }
    }
  }
  catch (e) {
    if (isCurrentPlayback(scope, token)) {
      if (scope === 'live') {
        livePlaybackPlan.value = null
        livePlaybackToken.value = 0
        livePlaybackStatus.value = 'error'
        setLivePlaybackError(String(e))
      } else {
        vodPlaybackPlan.value = null
        vodPlaybackToken.value = 0
        vodPlaybackStatus.value = 'error'
        setVodPlaybackError(String(e))
      }
    }
  }
}

async function stopPlayback(scope: PlaybackScope) {
  const ownsPlayer = activePlayback.value?.scope === scope
  const token = ownsPlayer ? activePlayback.value!.token : 0
  if (scope === 'live') {
    livePlaybackPlan.value = null
    livePlaybackToken.value = 0
    liveNowPlaying.value = ''
    livePlaybackStatus.value = 'idle'
    livePlaybackError.value = ''
  } else {
    // 切页/停止：让自动任务失效并取消下一集预载。
    vodAutomation.stop()
    void releasePreload()
    vodPlayerLoading.value = false
    vodPlaybackPlan.value = null
    vodPlaybackToken.value = 0
    vodNowPlaying.value = ''
    currentVod.value = null
    currentLibraryPath.value = ''
    vodPlaybackPosition.value = 0
    vodPlaybackStatus.value = 'idle'
    vodPlaybackError.value = ''
  }
  if (ownsPlayer) {
    activePlayback.value = null
    playbackOwner.value = null
    // 不 await：这一句是 mpv 的 IPC 往返，主循环忙（开流、缓冲、慢源）时要等到
    // 命令应答超时（15s），页面切换就被卡在后面几秒不动。
    // 后端先同步作废 token 再暂停，所以这里放手也不会让旧播放串味：
    // 迟到的 StopPlayback 遇到更新的 token 会自己失效。
    void ShellService.StopPlayback(token).catch(() => {})
  }
}

async function pauseStalePlayback(token: number) {
  if (!shouldPauseStalePlayback(activePlayback.value)) return
  try { await ShellService.StopPlayback(token) } catch { /* 过期播放尚未建立时无需处理 */ }
}

function beginPlayback(scope: PlaybackScope): number {
  const token = ++nextPlaybackToken
  activePlayback.value = { scope, token }
  playbackOwner.value = scope
  return token
}

// vodAutomation 是点播自动切集/自动换源的唯一协调器：它只做决策与编排，
// 实际播放仍走 doPlayEpisode，两边的 token/代际互相校验。
const vodAutomation = new VodAutomation({
  isCurrent: (token) => isCurrentPlayback('vod', token),
  settings: () => playbackSettings.value,
  currentEpisodeID: () => currentEpisodeID.value,
  currentEpisodeName: () => vodNowPlaying.value,
  activeSource: () => activeSource.value,
  currentSourceEpisodes: () => activeEpisodes.value,
  allEpisodes: () => vodDetail.value?.Episodes ?? [],
  sources: () => vodDetail.value?.Sources ?? [],
  position: () => vodPlaybackPosition.value,
  playEpisode: async (episode, seek, automated) => {
    const site = detailSite.value || activeSite.value
    const played = await doPlayEpisode(site, episode.ID, episode.Name, episode.Source, seek, automated)
    if (played) await applyPendingSeek()
    return played
  },
  onAllSourcesFailed: () => {
    vodPlaybackStatus.value = 'error'
    setVodPlaybackError('所有线路均无法播放当前剧集')
  },
} satisfies VodAutomationHost)

// onVodPlaybackSignal 接收 PlaybackView 的标准化信号；组件只上报，决策在这里。
function onVodPlaybackSignal(token: number, state: PlaybackState, message?: string) {
  if (!isCurrentPlayback('vod', token)) return
  if (state === 'ended') {
    void vodAutomation.ended(token)
    return
  }
  if (state === 'error' && message) setVodPlaybackError(message)
  if (state === 'playing' || state === 'error') vodPlayerLoading.value = false
  if (state === 'ready') applySkip(token)
  vodAutomation.signal(token, state)
}

// onPlaybackEvent 消费后端桥接的 mpv 事件：只接受与当前点播 token 一致的事件，
// 旧会话的事件一律丢弃。
function onPlaybackEvent(payload: unknown) {
  const data = payload as { Token?: number; Kind?: string; Position?: number } | null | undefined
  const token = data?.Token
  if (!token || token !== vodPlaybackToken.value || !isCurrentPlayback('vod', token)) return
  switch (data?.Kind) {
    case 'position':
      vodPlaybackPosition.value = data.Position ?? vodPlaybackPosition.value
      applySkip(token)
      break
    case 'playing':
    case 'buffering':
    case 'error':
      vodAutomation.signal(token, data.Kind)
      break
    case 'ended':
      void vodAutomation.ended(token)
      break
  }
}

// loadVodSkipMarks 读取当前影片的跳过标记；失败按未标记处理，不影响播放。
async function loadVodSkipMarks(site: string) {
  const vodID = vodDetail.value?.ID
  if (!site || !vodID) return
  try {
    vodSkipMarks.value = await ShellService.GetVodSkipMarks(site, vodID) as unknown as VodSkipMarks
  } catch { vodSkipMarks.value = { IntroEnd: 0, OutroStart: 0 } }
}

// showSkipNotice 在画面上短暂提示跳过结果。
function showSkipNotice(text: string) {
  vodSkipNotice.value = text
  if (skipNoticeTimer !== null) clearTimeout(skipNoticeTimer)
  skipNoticeTimer = setTimeout(() => { vodSkipNotice.value = ''; skipNoticeTimer = null }, 1500)
}

// applySkip 用统一判定决定是否跳片头/片尾；Web 走 seek-to，mpv 直接 Seek。
function applySkip(token: number) {
  if (!isCurrentPlayback('vod', token)) return
  const action = resolveSkipAction(vodPlaybackPosition.value, vodPlaybackDuration.value, vodSkipMarks.value, vodSkipRuntime)
  if (!action) return
  const isWeb = vodPlaybackPlan.value?.Backend === 'web'
  if (action === 'intro') {
    vodSkipRuntime = { ...vodSkipRuntime, introSkipped: true }
    const target = vodSkipMarks.value.IntroEnd
    if (isWeb) pendingSeek.value = target
    else void ShellService.Seek(target).catch(() => {})
    showSkipNotice('已跳过片头')
    return
  }
  vodSkipRuntime = { ...vodSkipRuntime, outroSkipped: true }
  // 跳到结尾以触发 ended → 自动切集。总时长未知（HLS 常见 Infinity）时给一个
  // 超大目标值，由播放器钳到结尾，而不是用当前位置（那等于没跳）。
  if (isWeb) pendingSeek.value = vodPlaybackDuration.value > 0 ? vodPlaybackDuration.value : 1e9
  else void ShellService.Seek(1e9).catch(() => {})
  showSkipNotice('已跳过片尾')
}

// 标记动作：记录当前位置并持久化；片尾标记当集即生效。
async function markSkipAt(kind: 'intro' | 'outro', position: number) {
  const site = currentVod.value?.site || detailSite.value || activeSite.value
  const vodID = currentVod.value?.vodID || vodDetail.value?.ID
  if (!site || !vodID) return
  const next = { ...vodSkipMarks.value }
  if (kind === 'intro') next.IntroEnd = position
  else next.OutroStart = position
  vodSkipMarks.value = next
  vodSkipRuntime = kind === 'intro' ? { ...vodSkipRuntime, introSkipped: true } : { ...vodSkipRuntime, outroSkipped: false }
  showSkipNotice(kind === 'intro' ? '已标记片头结束' : '已标记片尾开始')
  try { await ShellService.SetVodSkipMarks(site, vodID, next) } catch (e) { handleError(e) }
}

// resetSkipMark 把某一项重置为默认：片头 = 00:00、片尾 = 总时长，都表示不跳过。
async function resetSkipMark(kind: 'intro' | 'outro') {
  const site = currentVod.value?.site || detailSite.value || activeSite.value
  const vodID = currentVod.value?.vodID || vodDetail.value?.ID
  if (!site || !vodID) return
  const next = { ...vodSkipMarks.value }
  if (kind === 'intro') next.IntroEnd = 0
  else next.OutroStart = 0
  vodSkipMarks.value = next
  vodSkipRuntime = kind === 'intro' ? { ...vodSkipRuntime, introSkipped: false } : { ...vodSkipRuntime, outroSkipped: false }
  showSkipNotice(kind === 'intro' ? '片头已重置为 00:00' : '片尾已重置为片尾')
  try { await ShellService.SetVodSkipMarks(site, vodID, next) } catch (e) { handleError(e) }
}

// releasePreload 释放当前下一集预载；切集、换源、停止与卸载都会调用。
async function releasePreload() {
  preloadGeneration++
  const plan = preloadPlan.value
  preloadPlan.value = null
  if (!plan?.ID) return
  try { await ShellService.ReleasePreload(plan.ID) } catch { /* 预载释放失败不影响当前播放 */ }
}

// schedulePreload 在开启预载且当前线路存在下一集时后台预载下一集。
// 预载的任何失败、超时或取消都只影响预载本身。
async function schedulePreload(token: number, site: string, epID: string, source: string) {
  if (!playbackSettings.value.PreloadNext) return
  const next = nextEpisodeInSource(activeEpisodes.value, source, epID)
  if (!next) return
  const generation = ++preloadGeneration
  try {
    const plan = await ShellService.PreloadVod(site, next.ID) as unknown as PlaybackPlan
    if (generation !== preloadGeneration || !isCurrentPlayback('vod', token)) {
      if (plan?.ID) { try { await ShellService.ReleasePreload(plan.ID) } catch { /* 过期预载已无意义 */ } }
      return
    }
    preloadPlan.value = plan
  } catch { /* 预载失败不影响当前播放 */ }
}

function isCurrentPlayback(scope: PlaybackScope, token: number): boolean {
  const active = activePlayback.value
  return !!active && active.scope === scope && active.token === token
}

async function onVodProgress(token: number, time: number, duration: number) {
  if (!isCurrentPlayback('vod', token)) return
  // 进度始终记录到运行时状态，供换源续播使用；持久化仍按 10 秒节流。
  vodPlaybackPosition.value = time
  if (duration > 0) vodPlaybackDuration.value = duration
  applySkip(token)
  if (!shouldRecordVodProgress(mode.value, vodView.value) || !currentVod.value) return
  const now = Date.now()
  if (now - lastProgressSave < 10000) return
  lastProgressSave = now
  try { await ShellService.UpdateVodProgress(currentVod.value.site, currentVod.value.vodID, time, duration) }
  catch { /* 进度保存失败不阻断 */ }
}

async function onLibraryProgress(token: number, time: number, duration: number) {
  if (!isCurrentPlayback('vod', token) || mode.value !== 'library' || !currentLibraryPath.value) return
  const now = Date.now()
  if (now - lastProgressSave < 10000) return
  lastProgressSave = now
  try {
    await ShellService.RecordLibraryProgress(currentLibraryPath.value, time, duration)
    await refreshHome()
  } catch { /* 进度保存失败不阻断播放 */ }
}

async function refreshLogs() {
  try { logs.value = await ShellService.GetLogs() } catch (e) { handleError(e) }
}

async function openLogs() {
  copyMsg.value = ''
  await refreshLogs()
  showLogs.value = true
}

async function copyLogs() {
  const text = logs.value
  if (!text) return
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
    } else {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      document.body.removeChild(ta)
    }
    copyMsg.value = '已复制到剪贴板'
  } catch (e) {
    errMsg.value = '复制失败：' + String(e)
  }
}

async function pollMpvProgress() {
  const token = vodPlaybackToken.value
  if (!isCurrentPlayback('vod', token) || !shouldRecordVodProgress(mode.value, vodView.value) || activePlaybackPlan.value?.Backend !== 'mpv') return
  try {
    const pos = await ShellService.Position()
    if (mode.value === 'library' && currentLibraryPath.value) {
      await ShellService.RecordLibraryProgress(currentLibraryPath.value, pos, 0)
      await refreshHome()
    } else if (currentVod.value) {
      await ShellService.UpdateVodProgress(currentVod.value.site, currentVod.value.vodID, pos, 0)
    }
  } catch { /* 忽略 */ }
}

async function loadSearchThreads() {
  try { searchThreads.value = await ShellService.SearchThreads() } catch (e) { handleError(e) }
}

async function loadSearchCacheTTL() {
  try { searchCacheTTL.value = await ShellService.SearchCacheTTLMinutes() } catch (e) { handleError(e) }
}

function openThreads() {
  showThreads.value = true
}

function openCacheTTL() {
  showCacheTTL.value = true
}

async function chooseThreads(n: number) {
  searchThreads.value = n
  try { await ShellService.SetSearchThreads(n) } catch (e) { handleError(e) }
  showThreads.value = false
}

async function chooseCacheTTL(n: number) {
  searchCacheTTL.value = n
  try { await ShellService.SetSearchCacheTTLMinutes(n) } catch (e) { handleError(e) }
  showCacheTTL.value = false
}

async function applyTheme(name: string) {
  currentTheme.value = name
  document.body.dataset.theme = name
  try { await ShellService.SetTheme(name) } catch (e) { handleError(e) }
  showTheme.value = false
}

async function applyContentCardStyle(style = contentCardStyle.value) {
  contentCardStyle.value = normalizeContentCardStyle(style)
  try { await ShellService.SetContentCardStyle(contentCardStyle.value) } catch (e) { handleError(e) }
  showContentCardStyle.value = false
}

async function loadTheme() {
  try {
    const theme = await ShellService.GetTheme()
    currentTheme.value = theme || 'default'
    document.body.dataset.theme = currentTheme.value
  } catch (e) { handleError(e) }
}

async function loadContentCardStyle() {
  try {
    contentCardStyle.value = normalizeContentCardStyle(await ShellService.GetContentCardStyle())
  } catch (e) { handleError(e) }
}

async function checkUpdate() {
  updateMsg.value = '检查中…'
  try {
    updateInfo.value = await ShellService.CheckUpdate()
    updateMsg.value = updateInfo.value.HasUpdate ? `发现新版本 ${updateInfo.value.LatestVersion}` : '已是最新版本'
  } catch (e) {
    updateMsg.value = '检查更新失败'
    handleError(e)
  }
}

function openContentCardStyle() {
  showContentCardStyle.value = true
}

function openTheme() {
  showTheme.value = true
}

onMounted(() => {
  refresh()
  loadTheme()
  loadContentCardStyle()
  void playbackSettingsStore.load()
  document.addEventListener('click', closeCardContextMenu)
  document.addEventListener('keydown', handleCardContextMenuKeydown)
  window.addEventListener('resize', syncSearchHistoryDropdownOnResize)
  Events.On('import:progress', (ev: any) => { importProgress.value = ev.data as Progress })
  Events.On('search:start', (ev: any) => {
    const data = ev.data as { ID: number; Token: number; Query: string }
    if (searching.value && data.Token === searchRequest.value && data.Query === activeSearchQuery.value && data.ID > searchFloorID.value) activeSearchID.value = data.ID
  })
  Events.On('search:progress', (ev: any) => {
    const data = ev.data as Progress & { ID?: number; Token?: number; Query?: string }
    if (searching.value && data.Token === searchRequest.value && data.ID !== undefined && data.ID > searchFloorID.value && data.Query === activeSearchQuery.value) {
      if (activeSearchID.value === 0) activeSearchID.value = data.ID
      if (data.ID === activeSearchID.value) searchProgress.value = data
    }
  })
  Events.On('search:result', (ev: any) => {
    const data = ev.data as { ID: number; Token: number; Query: string; Items: VodItem[] }
    if (searching.value && data.Token === searchRequest.value && data.ID > searchFloorID.value && data.Query === activeSearchQuery.value) {
      if (activeSearchID.value === 0) activeSearchID.value = data.ID
      if (data.ID !== activeSearchID.value) return
      // 积压进缓冲，~120ms 合并渲染一次：站点批量秒回时逐事件排序+重渲染
      // 数千张卡片会占死事件循环，连进度数字都跟着变卡。
      searchResultPending.push(...(data.Items ?? []))
      if (searchResultTimer === null) searchResultTimer = setTimeout(flushPendingSearchResults, 120)
    }
  })
  // mpv 播放事件由后端带 token 桥接过来；onPlaybackEvent 只接受当前点播会话的事件。
  Events.On('playback:event', (ev: any) => onPlaybackEvent(ev?.data))
  setInterval(pollMpvProgress, 10000)
})

onBeforeUnmount(() => {
  document.removeEventListener('click', closeCardContextMenu)
  document.removeEventListener('keydown', handleCardContextMenuKeydown)
  document.removeEventListener('click', onSourceHistoryDocClick)
  document.removeEventListener('keydown', onSourceHistoryKeydown)
  window.removeEventListener('resize', syncSearchHistoryDropdownOnResize)
  vodAutomation.stop()
  if (liveToastTimer !== null) clearTimeout(liveToastTimer)
  void releasePreload()
})

</script>

<template>
  <main class="container">
    <header>
      <h1 class="title">UnBox</h1>
      <p class="subtitle">{{ platform }} · 播放器{{ playerReady ? '就绪' : '未就绪' }}</p>
    </header>

    <div v-if="showMpvInstallPrompt" class="mpv-install" aria-live="polite">
      <span>{{ mpvInstallHint(platform) }}</span>
      <button @click="installMpv">{{ mpvInstallMode === 'download' ? '下载并安装 mpv' : '显示安装命令' }}</button>
      <button v-if="mpvInstallMode && mpvInstallMode !== 'download'" @click="recheckMpv">我已安装，重新检测</button>
      <p v-if="installMessage" class="install-cmd">{{ installMessage }}</p>
    </div>

    <nav class="tabs">
      <button :class="{ active: mode === 'home' }" @click="switchMode('home')">首页</button>
      <button :class="{ active: mode === 'vod' }" @click="switchMode('vod')">点播</button>
      <button :class="{ active: mode === 'live' }" @click="switchMode('live')">直播</button>
      <button :class="{ active: mode === 'library' }" @click="switchMode('library')">媒体库</button>
      <button :class="{ active: mode === 'search' }" @click="switchMode('search')">搜索</button>
      <button :class="{ active: mode === 'favorites' }" @click="switchMode('favorites')">收藏</button>
      <button class="settings-btn" :class="{ active: mode === 'settings' }" @click="switchMode('settings')">设置</button>
    </nav>

    <!-- 首页：观看历史 -->
    <section v-if="mode === 'home'" class="home">
      <h2>观看记录</h2>
      <p v-if="!homeHistory.length" class="home-empty">暂无观看记录，去「点播」看看吧</p>
      <ContentCardList
        v-else
        list-class="home-list"
        :items="homeCardItems"
        :style="contentCardStyle"
        deletable
        :active-delete-key="activeDeleteKey"
        @select="(i) => resumeVod(homeHistory[i])"
        @contextmenu="(i, event) => openCardContextMenu('history', homeHistory[i], event)"
        @remove="(i) => deleteHomeHistory(homeHistory[i])"
        @request-delete="requestDeleteContextCard"
      />
    </section>

    <!-- 点播搜索 -->
    <section v-if="mode === 'search'" class="search-page">
      <div class="search-page-head">
        <button class="vod-back" type="button" @click="backFromVodSearch">← 点播</button>
        <form class="search" @submit.prevent="vodSearch()">
          <!-- 进度浮在输入框右端（绝对定位）：不参与布局，搜索时输入框尺寸不变，
               既不会挤压输入框，也不会让下面的列表上下跳。 -->
          <span class="search-field">
            <input v-model="vodQuery" placeholder="搜索影片" :class="{ 'with-inline-progress': !!searchProgress }" />
            <span v-if="searchProgress" class="search-inline-progress" :title="searchProgress.Message">{{ searchProgress.Message }}</span>
          </span>
          <button type="submit">搜索</button>
          <button v-if="searching" type="button" @click="cancelSearch">取消</button>
        </form>
      </div>
      <div v-if="vodSearchHistory.length" class="search-history">
        <span class="search-history-title">历史搜索</span>
        <span ref="searchHistoryInline" class="search-history-inline">
          <span v-for="term in vodSearchHistory" :key="term" class="search-history-item">
            <button type="button" @click="useVodSearchHistory(term)">{{ term }}</button>
            <button type="button" class="row-delete" title="删除搜索词" @click="deleteVodSearchHistory(term)">×</button>
          </span>
        </span>
        <button type="button" class="search-history-toggle" @click="toggleSearchHistory" :title="searchHistoryExpanded ? '折叠' : '展开全部'"><span class="caret">›</span></button>
        <div v-if="searchHistoryExpanded" class="history-dropdown" :style="searchHistoryDropdownStyle">
          <span v-for="term in vodSearchHistory" :key="'d-' + term" class="search-history-item">
            <button type="button" @click="useVodSearchHistory(term)">{{ term }}</button>
            <button type="button" class="row-delete" title="删除搜索词" @click="deleteVodSearchHistory(term)">×</button>
          </span>
        </div>
      </div>
      <p v-if="showVodNoResults" class="home-empty">暂无搜索结果</p>
      <section class="vod-main search-results">
        <ContentCardList
          ref="searchListRef"
          :items="vodCardItems"
          :style="contentCardStyle"
          :divider-after="searchStrongCount"
          divider-label="弱相关结果"
          @select="(i) => openVodDetail(vodSearchItems[i])"
        />
      </section>
    </section>

    <!-- 点播收藏 -->
    <section v-if="mode === 'favorites'" class="favorites-page">
      <h2>点播收藏</h2>
      <p v-if="!vodFavorites.length" class="home-empty">暂无点播收藏</p>
      <ContentCardList
        v-else
        list-class="favorites-list"
        :items="favoriteCardItems"
        :style="contentCardStyle"
        deletable
        :active-delete-key="activeDeleteKey"
        @select="(i) => openVodFavorite(vodFavorites[i])"
        @contextmenu="(i, event) => openCardContextMenu('favorite', vodFavorites[i], event)"
        @remove="(i) => deleteVodFavorite(vodFavorites[i])"
        @request-delete="requestDeleteContextCard"
      />
    </section>

    <!-- 直播 -->
    <section v-if="mode === 'live'" class="layout live">
      <aside class="groups">
        <button :class="{ active: activeGroup === '__fav__' }" @click="loadFavorites">⭐ 收藏</button>
        <hr />
        <button v-for="g in groups" :key="g" :class="{ active: g === activeGroup }" :title="g === '*' ? '全部' : g" @click="activeGroup = g; reloadChannels()">
          <span class="g-clip"><span class="g-name">{{ g === '*' ? '全部' : g }}</span></span>
        </button>
      </aside>

      <aside class="player">
        <p v-if="liveNowPlaying" class="now">正在播放：{{ liveNowPlaying }}</p>
        <p v-if="livePlaybackStatus === 'error'" class="playback-error" aria-live="assertive">频道播放失败：{{ livePlaybackError }}</p>
        <PlaybackView :plan="livePagePlaybackPlan" @fallback="(id, position) => fallbackToMpv('live', id, livePlaybackToken, position)" />
      </aside>

      <section class="channels">
        <div v-if="groups.length <= 1" class="load-live">
          <p>直播源尚未加载</p>
          <button @click="loadLive">加载直播</button>
          <span v-if="importProgress && importProgress.Stage === 'live'" class="progress">{{ importProgress.Message }}</span>
        </div>
        <form class="search" @submit.prevent="doSearch"><input v-model="query" placeholder="搜索频道" /><button type="submit">搜索</button></form>
        <ul>
          <li v-for="c in channels" :key="c.ID" class="channel">
            <span class="name" :title="c.Name"><span class="name-text">{{ c.Name }}</span></span>
            <button title="播放" aria-label="播放" @click="play(c)">▶</button>
            <button :title="c.Favorited ? '取消收藏' : '收藏'" :aria-label="c.Favorited ? '取消收藏' : '收藏'" @click="toggleFav(c)">{{ c.Favorited ? '★' : '☆' }}</button>
          </li>
        </ul>
      </section>

      <div v-if="liveToast" class="app-toast" role="status" aria-live="polite">{{ liveToast }}</div>
    </section>

    <!-- 媒体库 -->
    <section v-if="mode === 'library'" class="library-page">
      <div class="library-toolbar">
        <h2>媒体库</h2>
        <ul class="library-dirs">
          <li v-for="dir in libraryDirs" :key="dir.Path">
            <span class="scrollx" @mouseenter="scrollxEnter" @mouseleave="scrollxLeave"><span class="scrollx-inner">{{ dir.Path }}</span></span>
            <button type="button" class="row-delete" title="移除目录" @click="removeLibraryDir(dir.Path)">移除</button>
          </li>
        </ul>
        <div class="library-actions">
          <button type="button" @click="addLibraryDir">添加目录</button>
          <button type="button" :disabled="libraryScanning" @click="rescanLibrary">{{ libraryScanning ? '扫描中…' : '重新扫描' }}</button>
        </div>
      </div>
      <form v-if="libraryAddingDir" class="library-add" @submit.prevent="confirmLibraryDir">
        <div class="library-add-input">
          <input v-model="libraryNewDir" autofocus placeholder="输入目录绝对路径" />
          <button type="button" class="library-add-browse" title="浏览目录…" @click="browseLibraryDir">浏览</button>
        </div>
        <button type="submit">确定</button>
        <button type="button" @click="libraryAddingDir = false; libraryNewDir = ''">取消</button>
      </form>
      <div class="library-body">
        <aside class="library-player">
          <p v-if="vodNowPlaying" class="now">正在播放：{{ vodNowPlaying }}</p>
          <p v-if="vodPlaybackStatus === 'preparing'" class="playback-status" aria-live="polite">正在加载本地视频…</p>
          <p v-if="vodPlaybackStatus === 'error'" class="playback-error" aria-live="assertive">本地视频播放失败：{{ vodPlaybackError }}</p>
          <PlaybackView :plan="libraryPagePlaybackPlan" :seek-to="pendingSeek" empty-text="点右侧视频开始播放" @fallback="(id, position) => fallbackToMpv('vod', id, vodPlaybackToken, position)" @progress="(time, duration) => onLibraryProgress(vodPlaybackToken, time, duration)" />
        </aside>
        <div class="library-side">
          <div v-if="libraryMessage" class="ok">{{ libraryMessage }}</div>
          <div v-if="libraryError" class="src-import-error"><span>{{ libraryError }}</span><button type="button" title="关闭" @click="libraryError = ''">✕</button></div>
          <div v-if="libraryUnavailable.length" class="library-warning">无法访问：{{ libraryUnavailable.join('、') }}</div>
          <p v-if="!libraryItems.length" class="home-empty">尚未扫描到视频</p>
          <ul v-else class="library-list">
            <li v-for="item in libraryItems" :key="item.Path" @click="playLibraryItem(item.Path)">
              <img v-if="item.Poster" :src="item.Poster" class="thumb" loading="lazy" alt="" @error="imgError" />
              <span class="library-item-info"><strong class="scrollx" @mouseenter="scrollxEnter" @mouseleave="scrollxLeave"><span class="scrollx-inner">{{ item.Name }}</span></strong><small class="scrollx" @mouseenter="scrollxEnter" @mouseleave="scrollxLeave"><span class="scrollx-inner">{{ item.Dir }}</span></small></span>
              <span v-if="libraryProgress(item.Path)?.Progress" class="library-progress">看到 {{ fmtProgress(libraryProgress(item.Path)!.Progress) }}</span>
            </li>
          </ul>
        </div>
      </div>
    </section>

    <!-- 点播 -->
    <section v-if="mode === 'vod'" class="vod">
      <div v-if="vodView === 'list'" class="vod-toolbar">
        <ThemedSelect v-if="vodLines.length > 1" v-model="activeLine" :options="vodLineOptions" aria-label="线路" @update:model-value="selectLine" />
        <ThemedSelect v-model="activeSite" :options="vodSiteOptions" aria-label="站点" @update:model-value="selectSite" />
        <button v-if="vodFilterGroups.length" ref="vodFilterToggle" type="button" class="vod-filter-toggle"
                :class="{ 'has-filter': hasActiveFilter(vodFilterActive) }"
                aria-haspopup="dialog" :aria-expanded="vodFilterOpen"
                @click="vodFilterOpen ? closeVodFilter() : openVodFilter()">筛选{{ hasActiveFilter(vodFilterActive) ? ' ·' : '' }}</button>
      </div>

      <div v-if="vodCategoryLoading" class="app-toast" role="status" aria-live="polite">正在加载分类…</div>
      <!-- 顶部只留状态；完整错误文本统一在底部错误条展示一次，避免上下重复。 -->
      <p v-else-if="vodCategoryError" class="vod-state vod-state-error" aria-live="assertive">分类加载失败</p>

      <div class="vod-layout" :class="{ 'cats-collapsed': catsCollapsed, 'without-cats': vodView !== 'list' }">
        <aside v-if="vodView === 'list'" class="vod-cats" :class="{ collapsed: catsCollapsed }">
          <div class="cats-head">
            <span class="cats-title">类目</span>
            <button class="cats-toggle" :title="catsCollapsed ? '展开类目' : '收起类目'" @click="catsCollapsed = !catsCollapsed">{{ catsCollapsed ? '»' : '«' }}</button>
          </div>
          <div class="cats-list">
            <button v-for="c in vodCategories" :key="c.ID" :class="{ active: c.ID === vodActiveCat }"
                    @click="selectVodCategory(c.ID)">{{ c.Title }}</button>
          </div>
        </aside>

        <section class="vod-main">
          <VodDetailHeader v-if="vodView === 'detail'" :now-playing="vodNowPlaying" @back="backFromVodDetail" />
          <template v-if="vodView !== 'detail'">
          <ContentCardList
            ref="vodListRef"
            :items="vodCardItems"
            :style="contentCardStyle"
            @wheel="onVodListWheel"
            @at-bottom-change="onVodListScroll"
            @select="(i) => openVodDetail(visibleVodItems[i])"
          />
          <div class="vod-list-footer">
            <!-- 已加载完且真实滑到最底就显示；没有内容时也算到底（列表无需滚动）。
                 用 visibility 占位显示，避免出现/隐藏时改变 footer 高度导致滚动位置抖动闪烁。 -->
            <span v-if="vodListEnd" class="vod-list-end" :class="{ visible: vodListAtBottom }">已经到达最底部</span>
            <!-- 只有一页或没有内容时不出现按钮，只留分割线；翻过多页到底才保留禁用按钮。 -->
            <div v-if="vodHasMore || vodPage > 1" class="vod-list-actions">
              <button
                type="button"
                class="vod-list-more"
                :disabled="vodListLoading || vodListEnd"
                @click="loadNextVodPage"
              >{{ vodListEnd ? '已加载完' : vodListLoading ? '正在加载…' : '继续加载' }}</button>
              <button v-if="vodListItems.length" type="button" class="vod-list-top" @click="scrollVodListTop">回到顶部</button>
            </div>
          </div>
          </template>
          <div v-else-if="vodView === 'detail' && vodDetail" class="vod-detail">
            <div class="vod-detail-top" :class="{ 'info-collapsed': infoCollapsed }">
              <div class="vod-player">
                <p v-if="vodPlaybackStatus === 'error'" class="playback-error" aria-live="assertive">剧集播放失败：{{ vodPlaybackError }}</p>
                <PlaybackView :plan="vodPagePlaybackPlan" :seek-to="pendingSeek" :loading="vodPlayerLoading" :skip-marks="vodSkipMarks" @mark-intro="(p) => markSkipAt('intro', p)" @mark-outro="(p) => markSkipAt('outro', p)" @reset-intro="resetSkipMark('intro')" @reset-outro="resetSkipMark('outro')" :suppress-fallback="playbackSettings.AutoSwitchSource" @fallback="(id, position) => fallbackToMpv('vod', id, vodPlaybackToken, position)" @playback="(state, message) => onVodPlaybackSignal(vodPlaybackToken, state, message)" @progress="(time, duration) => onVodProgress(vodPlaybackToken, time, duration)" />
                <PreloadView :plan="preloadPlan" />
                <div v-if="vodSkipNotice" class="skip-notice">{{ vodSkipNotice }}</div>
                <div v-if="(vodDetail.Sources ?? []).length" class="ep-src-tabs">
                  <button v-for="src in vodDetail.Sources" :key="src" :class="{ active: src === activeSource }" @click="selectEpisodeSource(src)">{{ src }}</button>
                </div>
                <div v-if="episodeRanges.length > 1" class="ep-pagination-wrap" role="navigation" aria-label="剧集分页">
                  <button class="ep-pagination-arrow" type="button" aria-label="向左滚动剧集分页" title="向左滚动" @click="scrollEpisodePages(-1)">‹</button>
                  <div ref="episodePagination" class="ep-pagination">
                    <button v-for="(range, index) in episodeRanges" :key="range.start" type="button"
                            :class="{ active: index === episodePage }" :aria-current="index === episodePage ? 'page' : undefined"
                            @click="selectEpisodePage(index)">{{ range.start }}~{{ range.end }}集</button>
                  </div>
                  <button class="ep-pagination-arrow" type="button" aria-label="向右滚动剧集分页" title="向右滚动" @click="scrollEpisodePages(1)">›</button>
                </div>
                <div class="ep-list">
                  <button v-for="ep in visibleEpisodes" :key="ep.ID" :class="{ active: ep.ID === currentEpisodeID }"
                          @click="playEpisode(ep)">{{ ep.Name }}</button>
                </div>
              </div>
              <div class="vod-info" :class="{ collapsed: infoCollapsed }">
                <button class="info-toggle" :title="infoCollapsed ? '展开详情' : '收起详情'" @click="infoCollapsed = !infoCollapsed">{{ infoCollapsed ? '«' : '»' }}</button>
                <div class="info-body">
                  <img v-if="vodDetail.Logo" :src="vodDetail.Logo" class="poster" referrerpolicy="no-referrer" @error="imgError" />
                  <h2>{{ vodDetail.Title }}</h2>
                  <p v-if="vodDetail.Type || vodDetail.Year || vodDetail.Area" class="meta">{{ [vodDetail.Type, vodDetail.Year, vodDetail.Area].filter(Boolean).join(' · ') }}</p>
                  <button class="favorite-toggle" type="button" :aria-pressed="vodFavorited" @click="toggleVodFavorite">{{ vodFavorited ? '取消收藏' : '收藏' }}</button>
                  <div class="desc" v-html="vodDetail.Description"></div>
                </div>
              </div>
            </div>
          </div>
        </section>
      </div>

      <div v-if="vodFilterOpen" class="vod-filter-mask" @click.self="closeVodFilter">
        <div ref="vodFilterCard" class="vod-filter-card" role="dialog" aria-modal="true" aria-label="点播筛选"
             tabindex="-1" @keydown.esc.stop="closeVodFilter">
          <VodFilterPanel v-model="vodFilterDraft" :groups="vodFilterGroups" />
          <div class="vod-filter-actions">
            <button type="button" @click="closeVodFilter">取消</button>
            <button type="button" class="primary" @click="applyVodFilter">确定</button>
          </div>
        </div>
      </div>
    </section>

    <!-- 设置 -->
    <section v-if="mode === 'settings'" class="settings-page">
      <p v-if="importProgress && importProgress.Stage !== 'live'" class="progress">{{ importProgress.Message }}</p>
      <p v-if="importSummary" class="ok">{{ importSummary }}</p>

      <section class="src-section">
        <h3>点播源</h3>
        <form class="src-add" @submit.prevent="importVodSource">
          <input v-model="vodSourceUrl" placeholder="粘贴点播源地址" :disabled="importing" />
          <button type="submit" :disabled="importing">{{ importingKind === 'vod' ? '导入中…' : '导入' }}</button>
          <span class="history-wrap">
            <button type="button" class="src-history-toggle" @click="toggleSourceHistory('vod')">{{ showVodHistory ? '收起历史' : '历史配置' }}</button>
          </span>
          <div v-if="showVodHistory && vodSources.length" class="history-dropdown">
            <span v-for="s in vodSources" :key="'vod-' + s.Ref" class="src-history-item">
              <span class="src-ref" :class="{ current: s.Ref === vodSources[0]?.Ref }" @click="reimportSource('vod', s.Ref)" @mouseenter="scrollxEnter" @mouseleave="scrollxLeave"><span class="scrollx-inner">{{ s.Ref }}</span></span>
              <button type="button" class="src-del" @click="deleteSource('vod', s.Ref)">删除</button>
            </span>
          </div>
        </form>
      </section>

      <section class="src-section">
        <h3>直播源</h3>
        <form class="src-add" @submit.prevent="importLiveSource">
          <input v-model="liveSourceUrl" placeholder="粘贴直播源地址（M3U/TXT/订阅）" :disabled="importing" />
          <button type="submit" :disabled="importing">{{ importingKind === 'live' ? '导入中…' : '导入' }}</button>
          <span class="history-wrap">
            <button type="button" class="src-history-toggle" @click="toggleSourceHistory('live')">{{ showLiveHistory ? '收起历史' : '历史配置' }}</button>
          </span>
          <div v-if="showLiveHistory && liveSources.length" class="history-dropdown">
            <span v-for="s in liveSources" :key="'live-' + s.Ref" class="src-history-item">
              <span class="src-ref" :class="{ current: s.Ref === liveSources[0]?.Ref }" @click="reimportSource('live', s.Ref)" @mouseenter="scrollxEnter" @mouseleave="scrollxLeave"><span class="scrollx-inner">{{ s.Ref }}</span></span>
              <button type="button" class="src-del" @click="deleteSource('live', s.Ref)">删除</button>
            </span>
          </div>
        </form>
      </section>

      <section class="src-section">
        <h3>搜索</h3>
        <div class="src-add">
          <button @click="openThreads">搜索线程：{{ searchThreads }} 个</button>
          <button @click="openCacheTTL">搜索缓存：{{ searchCacheTTL }} 分钟</button>
        </div>
      </section>

      <section class="src-section">
        <h3>证书豁免</h3>
        <p class="settings-hint">部分源站证书过期或使用自签证书，加入列表后会在证书校验失败时跳过校验重试一次。仅对信任的站点开启。</p>
        <form class="src-add" @submit.prevent="addInsecureTLSHost">
          <input v-model="insecureTLSInput" placeholder="例如 haiwaikan.com" />
          <button type="submit">添加</button>
          <button type="button" class="src-history-toggle" @click="toggleSourceHistory('tls')">{{ showTLSHistory ? '收起历史' : '豁免历史' }}</button>
          <div v-if="showTLSHistory && insecureTLSHosts.length" class="history-dropdown">
            <span v-for="host in insecureTLSHosts" :key="'tls-' + host" class="src-history-item">
              <span class="src-ref">{{ host }}</span>
              <button type="button" class="src-del" @click="removeInsecureTLSHost(host)">移除</button>
            </span>
          </div>
        </form>
        <p v-if="insecureTLSError" class="src-import-error">{{ insecureTLSError }}</p>
      </section>

      <section class="src-section">
        <h3>个性化</h3>
        <div class="settings-personalize">
          <button type="button" class="settings-choice" @click="openContentCardStyle">内容展示样式：{{ contentCardStyleLabel(contentCardStyle) }}</button>
          <button type="button" class="settings-choice" @click="openTheme">主题：{{ themeOptions.find(t => t.id === currentTheme)?.label || '默认' }}</button>
        </div>
      </section>

      <section class="src-section">
        <h3>播放设置</h3>
        <div class="settings-personalize">
          <button
            v-for="item in PLAYBACK_SETTING_ITEMS"
            :key="item.key"
            type="button"
            class="settings-choice"
            :class="{ active: playbackSettings[item.key] }"
            :title="item.hint"
            :aria-pressed="playbackSettings[item.key]"
            @click="togglePlaybackSetting(item.key, !playbackSettings[item.key])">{{ item.label }}：{{ playbackSettings[item.key] ? '开' : '关' }}</button>
        </div>
      </section>

      <section class="src-section">
        <h3>关于</h3>
        <div class="src-add about-actions">
          <button @click="checkUpdate">检查更新</button>
          <button @click="openAbout">关于我们</button>
          <button @click="showDisclaimer = true">免责条款</button>
          <button @click="showOpenSource = true">开源库</button>
          <button @click="openURL('https://github.com/teaGod-s/UnBox')">源码</button>
          <button @click="openDonations">捐助榜单</button>
        </div>
        <p v-if="updateMsg" class="home-empty">{{ updateMsg }}</p>
        <div v-if="updateInfo?.HasUpdate && updateInfo.URL" class="src-add">
          <button @click="openURL(updateInfo.URL)">点击下载新版本</button>
        </div>
      </section>

      <section class="src-section">
        <h3>日志</h3>
        <div class="src-add">
          <button @click="openLogs">查看日志</button>
        </div>
      </section>
    </section>

    <div v-if="showThreads" class="settings-overlay" @click.self="showThreads = false">
      <div class="settings-panel">
        <div class="settings-head">
          <h2>搜索线程</h2>
          <button @click="showThreads = false">✕</button>
        </div>
        <p class="threads-hint">全站搜索时同时请求的站点数，站点多时调大可加速</p>
        <div class="threads-options">
          <button v-for="n in [1, 4, 8, 16]" :key="n" :class="{ active: searchThreads === n }" @click="chooseThreads(n)">{{ n }}{{ n === 1 ? '（默认）' : '' }}</button>
        </div>
      </div>
    </div>

    <div v-if="showCacheTTL" class="settings-overlay" @click.self="showCacheTTL = false">
      <div class="settings-panel">
        <div class="settings-head">
          <h2>搜索缓存</h2>
          <button @click="showCacheTTL = false">✕</button>
        </div>
        <p class="threads-hint">从搜索结果进入详情页后返回时，缓存内保留搜索结果、避免重新搜索的时长</p>
        <div class="threads-options">
          <button v-for="n in [30, 240, 720, 1440]" :key="n" :class="{ active: searchCacheTTL === n }" @click="chooseCacheTTL(n)">{{ n === 30 ? '30 分钟（默认）' : n === 240 ? '4 小时' : n === 720 ? '12 小时' : '24 小时' }}</button>
        </div>
      </div>
    </div>

    <div v-if="showLogs" class="settings-overlay" @click.self="showLogs = false">
      <div class="settings-panel">
        <div class="settings-head">
          <h2>日志</h2>
          <button @click="showLogs = false">✕</button>
        </div>
        <div class="log-toolbar">
          <button @click="refreshLogs">刷新</button>
          <button @click="copyLogs">复制</button>
          <span v-if="copyMsg" class="ok">{{ copyMsg }}</span>
        </div>
        <pre v-if="logs" class="log-view">{{ logs }}</pre>
        <p v-else class="home-empty">暂无日志</p>
      </div>
    </div>

    <div v-if="showAbout" class="settings-overlay" @click.self="showAbout = false">
      <div class="settings-panel">
        <div class="settings-head">
          <h2>关于 UnBox</h2>
          <button @click="showAbout = false">✕</button>
        </div>
        <div class="about-body">
          <img class="about-logo" src="/appicon.png" alt="UnBox logo" />
          <p>UnBox 是一个跨平台（Windows / macOS / Linux）的 TVBox 兼容桌面播放器，支持 IPTV 直播与视频点播，一个安装包装好即用。</p>
          <p class="about-ver">当前版本：{{ currentVersion }}</p>
          <p class="about-ver">内部版本：{{ internalVersion }}</p>
          <p>技术栈：Go 1.27 + Wails v3 + Vue 3 + TypeScript。完全开源，源码见「源码」按钮。</p>
        </div>
      </div>
    </div>

    <div v-if="showDisclaimer" class="settings-overlay" @click.self="showDisclaimer = false">
      <div class="settings-panel">
        <div class="settings-head">
          <h2>免责条款</h2>
          <button @click="showDisclaimer = false">✕</button>
        </div>
        <div class="disclaimer">
          <p>UnBox 是一个开源的「空壳」播放器，本身不提供、不存储、不制作任何影视内容，也不内置任何内容源。</p>
          <p>本软件仅为用户提供技术性的播放能力。用户自行导入的内容源（订阅、M3U、TVBox 源等）及其所指向的资源，均由第三方提供，与本软件无关。</p>
          <p>请遵守当地法律法规，仅将本软件用于访问您拥有合法权利或已获授权的内容。用户因使用本软件而产生的任何法律后果由用户自行承担，本软件及作者不承担任何责任。</p>
        </div>
      </div>
    </div>

    <div v-if="showOpenSource" class="settings-overlay" @click.self="showOpenSource = false">
      <div class="settings-panel">
        <div class="settings-head">
          <h2>开源库</h2>
          <button @click="showOpenSource = false">✕</button>
        </div>
        <ul class="oss-list">
          <li><a href="https://github.com/wailsapp/wails" target="_blank" rel="noopener">Wails</a><span class="oss-ver">v3.0.0</span><span class="oss-lic">MIT</span> — 桌面应用框架</li>
          <li><a href="https://gitlab.com/cznic/sqlite" target="_blank" rel="noopener">modernc.org/sqlite</a><span class="oss-ver">v1.61.0</span><span class="oss-lic">BSD-3</span> — 纯 Go SQLite</li>
          <li><a href="https://github.com/PuerkitoBio/goquery" target="_blank" rel="noopener">goquery</a><span class="oss-ver">v1.13.0</span><span class="oss-lic">BSD-3</span> — HTML 文档解析</li>
          <li><a href="https://github.com/dop251/goja" target="_blank" rel="noopener">goja</a><span class="oss-ver">2026-10-29</span><span class="oss-lic">MIT</span> — Go JavaScript 引擎</li>
          <li><a href="https://github.com/vuejs/core" target="_blank" rel="noopener">Vue</a><span class="oss-ver">v3.5.44</span><span class="oss-lic">MIT</span> — 前端框架</li>
          <li><a href="https://github.com/video-dev/hls.js" target="_blank" rel="noopener">hls.js</a><span class="oss-ver">v1.7.4</span><span class="oss-lic">Apache-2.0</span> — HLS 播放</li>
          <li><a href="https://github.com/xqq/mpegts.js" target="_blank" rel="noopener">mpegts.js</a><span class="oss-ver">v1.8.2</span><span class="oss-lic">MIT</span> — MPEG-TS / FLV 播放</li>
          <li><a href="https://github.com/cure53/DOMPurify" target="_blank" rel="noopener">DOMPurify</a><span class="oss-ver">v3.4.17</span><span class="oss-lic">Apache-2.0</span> — HTML 清洗</li>
        </ul>
      </div>
    </div>

    <div v-if="showDonations" class="settings-overlay" @click.self="showDonations = false">
      <div class="settings-panel donation-leaderboard" role="dialog" aria-modal="true" aria-labelledby="donation-leaderboard-title">
        <div class="settings-head">
          <h2 id="donation-leaderboard-title">捐助榜单</h2>
          <button type="button" aria-label="关闭" @click="showDonations = false">✕</button>
        </div>
        <ul v-if="donationViewState === 'list'" class="donation-list">
          <li v-for="(donor, index) in donationLeaderboard.Donors" :key="donor.ID || 'anonymous-' + index">
            <img
              class="donation-avatar"
              :src="donor.Avatar || DEFAULT_DONOR_AVATAR"
              :alt="donor.Name + '的头像'"
              loading="lazy"
              referrerpolicy="no-referrer"
              @error="donorAvatarError"
            />
            <span class="donation-name">{{ donor.Name }}</span>
          </li>
        </ul>
        <p v-else-if="donationViewState === 'loading'" class="donation-empty">正在加载捐助榜单…</p>
        <p v-else-if="donationViewState === 'error'" class="donation-empty">加载失败，请稍后重试</p>
        <p v-else class="donation-empty">还没有捐助记录，感谢每一份支持</p>
        <div class="donation-footer">
          <span v-if="donationUpdatedText !== '未知'" class="donation-updated">数据更新于 {{ donationUpdatedText }}</span>
          <button type="button" class="donation-action" @click="openURL(DONATE_URL)">捐助</button>
        </div>
      </div>
    </div>

    <div v-if="deleteConfirmation" class="settings-overlay" @click.self="closeDeleteConfirmation">
      <div class="settings-panel delete-confirmation" role="dialog" aria-modal="true" aria-labelledby="delete-confirmation-title">
        <div class="settings-head">
          <h2 id="delete-confirmation-title">确认删除</h2>
          <button type="button" aria-label="关闭" @click="closeDeleteConfirmation">✕</button>
        </div>
        <p>{{ deleteConfirmation.kind === 'history' ? '确定删除这条观看记录吗？' : '确定删除这条收藏吗？' }}</p>
        <div class="delete-confirmation-actions">
          <button type="button" @click="closeDeleteConfirmation">取消</button>
          <button type="button" class="danger" @click="confirmDeleteContextCard">删除</button>
        </div>
      </div>
    </div>

    <div v-if="showContentCardStyle" class="settings-overlay" @click.self="showContentCardStyle = false">
      <div class="settings-panel settings-choice-panel">
        <div class="settings-head">
          <h2>内容展示样式</h2>
          <button type="button" aria-label="关闭" @click="showContentCardStyle = false">✕</button>
        </div>
        <p class="settings-choice-hint">控制点播、首页记录和收藏页的内容展示方式</p>
        <div class="settings-choice-options">
          <button v-for="style in contentCardStyleOptions" :key="style.value" type="button" :class="{ active: contentCardStyle === style.value }" @click="applyContentCardStyle(style.value)">{{ style.label }}</button>
        </div>
      </div>
    </div>

    <div v-if="showTheme" class="settings-overlay" @click.self="showTheme = false">
      <div class="settings-panel settings-choice-panel">
        <div class="settings-head">
          <h2>主题</h2>
          <button type="button" aria-label="关闭" @click="showTheme = false">✕</button>
        </div>
        <div class="theme-grid">
          <button v-for="t in themeOptions" :key="t.id" type="button" :class="{ active: currentTheme === t.id }" :data-theme="t.id" @click="applyTheme(t.id)">{{ t.label }}</button>
        </div>
      </div>
    </div>

    <p v-if="vodDetailLoading" class="detail-loading" role="status" aria-live="polite">正在加载《{{ vodDetailLoading }}》…</p>

    <div v-if="vodSourceDead" class="settings-overlay" @click.self="vodSourceDeadBack">
      <div class="settings-panel vod-source-dead" role="dialog" aria-modal="true" aria-labelledby="vod-source-dead-title">
        <div class="settings-head">
          <h2 id="vod-source-dead-title">无法访问点播源</h2>
          <button type="button" aria-label="关闭" @click="vodSourceDeadBack">✕</button>
        </div>
        <p>站点「{{ vodSourceDead.info.siteName }}」暂时无法连接，无法打开《{{ vodSourceDead.info.vodTitle }}》。</p>
        <p class="vod-source-dead-cause">原因：{{ vodSourceDead.info.message }}</p>
        <p class="vod-source-dead-hint">{{ deadCertExemptHost ? '该站点的 HTTPS 证书已过期或不受信任，加入豁免后会跳过证书校验重试一次。' : '可以从其他站点找这部剧继续看，或者换个站点重新收藏。' }}</p>
        <div class="vod-source-dead-actions">
          <button type="button" @click="vodSourceDeadBack">{{ vodSourceDeadBackLabel(vodSourceDead.origin) }}</button>
          <button v-if="deadCertExemptHost" type="button" class="primary" @click="exemptCertHost(deadCertExemptHost)">一键豁免并重试</button>
          <button type="button" :class="{ primary: !deadCertExemptHost }" @click="vodSourceDeadSearch">全站搜索该剧</button>
        </div>
      </div>
    </div>

    <div v-if="errMsg" class="error-box">
      <span class="error-text">{{ errMsg }}</span>
      <button v-if="certExemptHost" type="button" class="error-exempt" @click="exemptCertHost(certExemptHost)">一键豁免 {{ certExemptHost }} 并重试</button>
      <button class="error-close" title="关闭" @click="errMsg = ''">✕</button>
    </div>
  </main>
</template>
