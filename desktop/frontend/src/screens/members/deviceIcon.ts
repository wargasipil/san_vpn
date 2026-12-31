// A guess at a member's device from its name, for its icon only (as the
// Android app guesses).
import { CpuIcon, LaptopIcon, MonitorIcon, ServerIcon, SmartphoneIcon, type LucideIcon } from 'lucide-react'

export function deviceIcon(name: string): LucideIcon {
  const n = name.toLowerCase()
  if (/phone|pixel|galaxy|android|redmi|xiaomi|oppo|vivo/.test(n)) return SmartphoneIcon
  if (/laptop|notebook|book/.test(n)) return LaptopIcon
  if (/vps|server|srv|cloud|relay/.test(n)) return ServerIcon
  if (/pi|build|nas|box/.test(n)) return CpuIcon
  return MonitorIcon
}
