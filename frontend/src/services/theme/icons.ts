import {BookOpen, Boxes, Box, House, LayoutDashboard, Palette, Search, Sun, Telescope, Orbit, Star, Stars, Sparkles,
  Activity, Aperture, Archive, Bell, CircleUser, Cpu, Database, Earth, Folder, Globe, Heart, Layers, List, LogIn,
  Menu, MessageSquare, Moon, Network, Package, Pencil, Play, RefreshCw, Rocket, Server, Settings, Wrench, Users, Zap,
  Image, Circle, Square, Minus, Type, Columns2, Rows2, Grid2X2, MousePointer2, Blend, Group, SeparatorHorizontal, Frame,
} from '@lucide/vue'
import type {Component} from 'vue'

// 静态列举常用图标，避免按用户提供的名称动态加载资源，亦避免打包完整图标全集。
export const glyphs: Record<string, Component> = {
  house: House, box: Box, orbit: Orbit, earth: Earth, rocket: Rocket, star: Star, stars: Stars,
  telescope: Telescope, sparkle: Sparkles, moon: Moon, sun: Sun, globe: Globe, aperture: Aperture,
  book: BookOpen, boxes: Boxes, dashboard: LayoutDashboard, palette: Palette, search: Search, bolt: Zap,
  log: List, menu: Menu, message: MessageSquare, server: Server, tools: Wrench, folder: Folder, users: Users,
  account: CircleUser, login: LogIn, bell: Bell, package: Package, settings: Settings, layers: Layers,
  cpu: Cpu, archive: Archive, data: Database, network: Network, activity: Activity, refresh: RefreshCw,
  heart: Heart, edit: Pencil, play: Play, image: Image, circle: Circle, square: Square, line: Minus,
}
export const glyph = (name?: string) => name && Object.hasOwn(glyphs, name) ? glyphs[name] : Orbit
export const layerIcons: Record<string, Component> = {
  image: Image, text: Type, button: MousePointer2, icon: Star, rectangle: Square, circle: Circle, line: Minus,
  gradient: Blend, column: Columns2, row: Rows2, grid: Grid2X2, group: Group, container: Frame, divider: SeparatorHorizontal,
  search: Search, results: LayoutDashboard, region: Box, tabs: Menu,
}
