import React from 'react';
import { InvoiceStatusBadge as CanonicalInvoiceStatusBadge } from '@/components/invoice/InvoiceStatus';
import type { InvoiceStatus as CanonicalInvoiceStatus } from '@/types';


export type InvoiceStatus = 'Created' | 'Listed' | 'Funded' | 'Active' | 'Confirmed' | 'Repaid' | 'Defaulted' | 'Expired' | string;
export type InvoiceStatusType = CanonicalInvoiceStatus | string;
export interface InvoiceStatusBadgeProps {
  status: InvoiceStatusType;
}

export const InvoiceStatusBadge: React.FC<InvoiceStatusBadgeProps> = ({ status }) => {
  return <CanonicalInvoiceStatusBadge status={status as CanonicalInvoiceStatus} />;
};

export default InvoiceStatusBadge;
