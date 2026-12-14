import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { StatusBadge } from './StatusBadge';

describe('StatusBadge', () => {
  it('renders custom label and normalized status', () => {
    render(<StatusBadge status="replicated" label="Replica: replicated" />);
    expect(screen.getByText('Replica: replicated')).toBeInTheDocument();
  });

  it('formats underscore statuses when label omitted', () => {
    render(<StatusBadge status="partial_failure" />);
    expect(screen.getByText('partial failure')).toBeInTheDocument();
  });
});

