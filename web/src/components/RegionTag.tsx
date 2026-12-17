import React from 'react';
import { Tag } from 'antd';
import { useApp } from '../context/AppContext';
import { formatRegionLabel } from '../utils/regions';

interface RegionTagProps {
  code?: string;
  color?: string;
}

export const RegionTag: React.FC<RegionTagProps> = ({ code, color = 'blue' }) => {
  const { locale } = useApp();
  if (!code) return <span>-</span>;
  return <Tag color={color}>{formatRegionLabel(code, locale)}</Tag>;
};
