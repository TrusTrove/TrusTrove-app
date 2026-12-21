import React from 'react';
import { InvoiceStatus, InvoiceStatusBadge as CanonicalInvoiceStatusBadge } from '@/components/invoice/InvoiceStatus';

export type { InvoiceStatus };


export type InvoiceStatus = 'Created' | 'Listed' | 'Funded' | 'Active' | 'Confirmed' | 'Repaid' | 'Defaulted' | 'Expired' | string;
export interface InvoiceStatusBadgeProps {
  status: InvoiceStatus;
}

export const InvoiceStatusBadge: React.FC<InvoiceStatusBadgeProps> = ({ status }) => {
  return <CanonicalInvoiceStatusBadge status={status} />;
};

export default InvoiceStatusBadge;
