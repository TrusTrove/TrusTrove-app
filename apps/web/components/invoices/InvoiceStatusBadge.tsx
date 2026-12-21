import React from 'react';


export const InvoiceStatusBadge: React.FC<InvoiceStatusBadgeProps> = ({ status }) => {
  const normalized = typeof status === 'string' ? status.toLowerCase() : 'created';
  let bgColor = 'bg-gray-100 text-gray-800';
  if (normalized === 'paid' || normalized === 'repaid') bgColor = 'bg-green-100 text-green-800';
  else if (normalized === 'pending') bgColor = 'bg-yellow-100 text-yellow-800';
  else if (normalized === 'expired') bgColor = 'bg-red-100 text-red-800';
  else if (normalized === 'listed') bgColor = 'bg-blue-100 text-blue-800';
  else if (normalized === 'cancelled' || normalized === 'defaulted') bgColor = 'bg-gray-200 text-gray-600';

  return (
    <span className={`px-2.5 py-0.5 rounded-full text-xs font-medium ${bgColor}`}>
      {normalized.charAt(0).toUpperCase() + normalized.slice(1)}
    </span>
  );
};
export type InvoiceStatus = 'Created' | 'Listed' | 'Funded' | 'Active' | 'Confirmed' | 'Repaid' | 'Defaulted' | 'Expired' | string;

interface InvoiceStatusBadgeProps {
  status: InvoiceStatus;
}

export { InvoiceStatus, InvoiceStatusBadge } from '@/components/invoice/InvoiceStatus';

export const InvoiceStatusBadgeOld: React.FC<InvoiceStatusBadgeProps> = ({ status }) => {
  const normalized = typeof status === 'string' ? status.toLowerCase() : 'created';
  let bgColor = 'bg-gray-100 text-gray-800';
  if (normalized === 'paid' || normalized === 'repaid') bgColor = 'bg-green-100 text-green-800';
  else if (normalized === 'pending') bgColor = 'bg-yellow-100 text-yellow-800';
  else if (normalized === 'expired') bgColor = 'bg-red-100 text-red-800';
  else if (normalized === 'listed') bgColor = 'bg-blue-100 text-blue-800';
  else if (normalized === 'cancelled' || normalized === 'defaulted') bgColor = 'bg-gray-200 text-gray-600';

  return (
    <span className={`px-2.5 py-0.5 rounded-full text-xs font-medium ${bgColor}`}>
      {normalized.charAt(0).toUpperCase() + normalized.slice(1)}
    </span>
  );
};

export default InvoiceStatusBadge;
