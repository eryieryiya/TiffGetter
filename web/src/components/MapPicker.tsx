import { useEffect, useRef, useState } from 'react'
import L from 'leaflet'
import 'leaflet/dist/leaflet.css'
import { Modal } from './Modal'

interface MapPickerProps {
  initialLat: number
  initialLon: number
  onConfirm: (lat: number, lon: number) => void
  onClose: () => void
}

type Basemap = 'satellite' | 'street'

const BASEMAPS: Record<Basemap, { url: string; attribution: string }> = {
  satellite: {
    url: 'https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}',
    attribution: '© Esri, Maxar, Earthstar Geographics',
  },
  street: {
    url: 'https://server.arcgisonline.com/ArcGIS/rest/services/World_Street_Map/MapServer/tile/{z}/{y}/{x}',
    attribution: '© Esri, HERE, Garmin, © OpenStreetMap contributors',
  },
}

export function MapPicker({ initialLat, initialLon, onConfirm, onClose }: MapPickerProps) {
  const containerRef = useRef<HTMLDivElement | null>(null)
  const mapRef = useRef<L.Map | null>(null)
  const markerRef = useRef<L.CircleMarker | null>(null)
  const [basemap, setBasemap] = useState<Basemap>('satellite')
  const [picked, setPicked] = useState<{ lat: number; lon: number } | null>(null)

  useEffect(() => {
    const container = containerRef.current
    if (!container) {
      return
    }
    const map = L.map(container, {
      center: [initialLat, initialLon],
      zoom: 12,
      zoomControl: true,
    })
    mapRef.current = map
    const handleClick = (event: L.LeafletMouseEvent) => {
      const lat = event.latlng.lat
      const lon = event.latlng.lng
      if (markerRef.current) {
        markerRef.current.remove()
      }
      markerRef.current = L.circleMarker([lat, lon], {
        radius: 8,
        color: '#ff3864',
        weight: 2,
        fillColor: '#ff3864',
        fillOpacity: 0.65,
      }).addTo(map)
      markerRef.current.bindTooltip(`${lat.toFixed(6)}, ${lon.toFixed(6)}`, { direction: 'top' })
      setPicked({ lat, lon })
    }
    map.on('click', handleClick)
    return () => {
      map.off('click', handleClick)
      map.remove()
      mapRef.current = null
      markerRef.current = null
    }
  }, [initialLat, initialLon])

  useEffect(() => {
    const map = mapRef.current
    if (!map) {
      return
    }
    const layer = L.tileLayer(BASEMAPS[basemap].url, {
      maxZoom: 19,
      attribution: BASEMAPS[basemap].attribution,
    }).addTo(map)
    return () => {
      map.removeLayer(layer)
    }
  }, [basemap])

  return (
    <Modal
      title="地图选点"
      wide
      onClose={onClose}
      footer={
        <>
          <span className="muted">
            {picked ? `已选择：${picked.lat.toFixed(6)}, ${picked.lon.toFixed(6)}` : '在地图上点击选择点位'}
          </span>
          <span className="spacer" />
          <button type="button" className="btn btn-ghost" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-primary"
            disabled={!picked}
            onClick={() => {
              if (picked) {
                onConfirm(picked.lat, picked.lon)
              }
            }}
          >
            确认选点
          </button>
        </>
      }
    >
      <div className="map-toolbar">
        <label className="field-inline">
          底图
          <select className="input" value={basemap} onChange={(event) => setBasemap(event.target.value as Basemap)}>
            <option value="satellite">卫星图</option>
            <option value="street">矢量图</option>
          </select>
        </label>
        <span className="muted">{BASEMAPS[basemap].attribution}</span>
      </div>
      <div className="map-container" ref={containerRef} />
    </Modal>
  )
}
