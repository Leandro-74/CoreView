#!/bin/sh
set -eu

if [ -r /sys/class/thermal/thermal_zone0/temp ]; then
  raw=$(cat /sys/class/thermal/thermal_zone0/temp)
  temp=$(awk -v r="$raw" 'BEGIN { printf "%.1f", r / 1000.0 }')
  printf '{"values":{"board_temp_c":%s,"source":"thermal_zone0"}}\n' "$temp"
else
  printf '{"values":{"board_temp_c":42.0,"source":"synthetic"}}\n'
fi
