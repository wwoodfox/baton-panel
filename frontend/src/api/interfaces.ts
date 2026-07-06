import http from './client'

export interface InterfaceSnapshot {
  network: NetworkInterface[]
  usb: USBDevice[]
}

export interface NetworkInterface {
  name: string
  type: 'loopback' | 'wifi' | 'cellular' | 'ethernet' | 'unknown'
  operState: string
  up: boolean
  carrier: boolean
  defaultRoute: boolean
  mac: string
  mtu: number
  ipv4: string[]
  ipv6: string[]
  rxBytes: number
  txBytes: number
}

export interface USBDevice {
  path: string
  bus: string
  device: string
  vendorId: string
  productId: string
  manufacturer: string
  product: string
  driver: string
}

export async function getInterfaceSnapshot(): Promise<InterfaceSnapshot> {
  const { data } = await http.get<InterfaceSnapshot>('/interfaces')
  return {
    network: data.network ?? [],
    usb: data.usb ?? [],
  }
}
