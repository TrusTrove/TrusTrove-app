import React from 'react';
import { InvoiceStatusBadge as CanonicalInvoiceStatusBadge } from '@/components/invoice/InvoiceStatus';
import type { InvoiceStatus } from '@/types';



export type InvoiceStatus = 'Created' | 'Listed' | 'Funded' | 'Active' | 'Confirmed' | 'Repaid' | 'Defaulted' | 'Expired' | string;
export interface InvoiceStatusBadgeProps {
  status: InvoiceStatus;
}

export const InvoiceStatusBadge: React.FC<InvoiceStatusBadgeProps> = ({ status }) => {
  return <CanonicalInvoiceStatusBadge status={status} />;
};

export default InvoiceStatusBadge;
