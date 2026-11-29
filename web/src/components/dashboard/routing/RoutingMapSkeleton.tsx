import React from 'react';
import clsx from 'clsx';

import { sharedResizeObserverHub } from '../../../performance/resizeObserverHub';
import { LoadingRegion, Placeholder } from '../../common/Placeholder';
import styles from './RoutingMapSkeleton.module.css';

interface Point {
  x: number;
  y: number;
}

const CLIENT_PLACEHOLDER_ROWS = [
  { name: 96, meta: 52 },
  { name: 78, meta: 64 },
  { name: 112, meta: 48 },
] as const;

const MODEL_PLACEHOLDER_ROWS = [
  { name: 108, meta: 56 },
  { name: 84, meta: 68 },
  { name: 122, meta: 48 },
] as const;

const TARGET_PLACEHOLDER_ROWS = [
  { name: 96, meta: 76 },
  { name: 120, meta: 58 },
  { name: 88, meta: 82 },
] as const;

function curve(from: Point, to: Point): string {
  const dx = (to.x - from.x) * 0.55;
  return `M ${from.x.toFixed(1)} ${from.y.toFixed(1)} C ${(from.x + dx).toFixed(1)} ${from.y.toFixed(1)}, ${(to.x - dx).toFixed(1)} ${to.y.toFixed(1)}, ${to.x.toFixed(1)} ${to.y.toFixed(1)}`;
}

export interface RoutingMapSkeletonProps {
  className?: string;
}

/**
 * First-load topology placeholder matching `RoutingMap`'s three-layer wire geometry
 * (clients and keys, models, credential targets) across desktop and narrow container
 * breakpoints.
 */
export const RoutingMapSkeleton = React.memo(function RoutingMapSkeleton({ className }: RoutingMapSkeletonProps) {
  const containerRef = React.useRef<HTMLDivElement>(null);
  const clientTileRefs = React.useRef<Array<HTMLSpanElement | null>>([]);
  const modelTileRefs = React.useRef<Array<HTMLSpanElement | null>>([]);
  const targetTileRefs = React.useRef<Array<HTMLSpanElement | null>>([]);
  const clientPathRefs = React.useRef<Array<SVGPathElement | null>>([]);
  const targetPathRefs = React.useRef<Array<SVGPathElement | null>>([]);

  const draw = React.useCallback(() => {
    const container = containerRef.current;
    if (!container) return;

    // Phase 1: Batch geometry reads before updating SVG path strings.
    const box = container.getBoundingClientRect();
    if (!(box.width > 0 && box.height > 0)) return;

    const clientAnchors = clientTileRefs.current.map((element) => {
      if (!element) return null;
      const rect = element.getBoundingClientRect();
      return { x: rect.right - box.left, y: rect.top + rect.height / 2 - box.top };
    });
    const modelAnchors = modelTileRefs.current.map((element) => {
      if (!element) return null;
      const rect = element.getBoundingClientRect();
      const y = rect.top + rect.height / 2 - box.top;
      return { in: { x: rect.left - box.left, y }, out: { x: rect.right - box.left, y } };
    });
    const targetAnchors = targetTileRefs.current.map((element) => {
      if (!element) return null;
      const rect = element.getBoundingClientRect();
      return { x: rect.left - box.left, y: rect.top + rect.height / 2 - box.top };
    });

    // Phase 2: Write only changed SVG path strings.
    for (let i = 0; i < CLIENT_PLACEHOLDER_ROWS.length; i += 1) {
      const path = clientPathRefs.current[i];
      const from = clientAnchors[i];
      const to = modelAnchors[i];
      if (!path) continue;
      const d = from && to ? curve(from, to.in) : '';
      if (path.getAttribute('d') !== d) path.setAttribute('d', d);
    }
    for (let i = 0; i < TARGET_PLACEHOLDER_ROWS.length; i += 1) {
      const path = targetPathRefs.current[i];
      const from = modelAnchors[i];
      const to = targetAnchors[i];
      if (!path) continue;
      const d = from && to ? curve(from.out, to) : '';
      if (path.getAttribute('d') !== d) path.setAttribute('d', d);
    }
  }, []);

  React.useLayoutEffect(() => {
    draw();
  }, [draw]);

  React.useEffect(() => {
    const container = containerRef.current;
    if (!container) return undefined;
    return sharedResizeObserverHub.observe(container, () => draw(), { freezeOnTransition: false });
  }, [draw]);

  return (
    <LoadingRegion className={clsx(styles['scope'], className)}>
      <div ref={containerRef} className={styles['map']} data-testid="routing-skeleton" aria-hidden="true">
        <svg className={styles['map-edges']}>
          {CLIENT_PLACEHOLDER_ROWS.map((_, index) => (
            <path
              key={`client:${index}`}
              ref={(element) => {
                clientPathRefs.current[index] = element;
              }}
              className={styles['edge']}
              style={{ '--placeholder-row': index + 1 } as React.CSSProperties}
            />
          ))}
          {TARGET_PLACEHOLDER_ROWS.map((_, index) => (
            <path
              key={`target:${index}`}
              ref={(element) => {
                targetPathRefs.current[index] = element;
              }}
              className={styles['edge']}
              style={{ '--placeholder-row': index + 1 } as React.CSSProperties}
            />
          ))}
        </svg>

        <div className={clsx(styles['map-column'], styles['column-clients'])}>
          <div className={styles['column-head']}>
            <Placeholder width={44} row={0} className="placeholder-line is-meta" />
          </div>
          {CLIENT_PLACEHOLDER_ROWS.map((row, index) => (
            <div key={index} className={styles['node']}>
              <span className={styles['row-text']}>
                <Placeholder width={row.name} row={index + 1} className="placeholder-line" />
                <Placeholder width={row.meta} row={index + 1} className="placeholder-line is-meta" />
              </span>
              <span
                ref={(element) => {
                  clientTileRefs.current[index] = element;
                }}
                className={styles['tile']}
              >
                <Placeholder width={18} height={18} row={index + 1} />
              </span>
            </div>
          ))}
        </div>

        <div className={clsx(styles['map-column'], styles['column-models'])}>
          <div className={styles['column-head']}>
            <Placeholder width={36} row={0} className="placeholder-line is-meta" />
          </div>
          {MODEL_PLACEHOLDER_ROWS.map((row, index) => (
            <div key={index} className={clsx(styles['node'], styles['node-stack'])}>
              <span
                ref={(element) => {
                  modelTileRefs.current[index] = element;
                }}
                className={styles['tile']}
              >
                <Placeholder width={18} height={18} row={index + 1} />
              </span>
              <span className={styles['row-text']}>
                <Placeholder width={row.name} row={index + 1} className="placeholder-line" />
                <Placeholder width={row.meta} row={index + 1} className="placeholder-line is-meta" />
              </span>
            </div>
          ))}
        </div>

        <div className={clsx(styles['map-column'], styles['column-targets'])}>
          <div className={styles['column-head']}>
            <Placeholder width={44} row={0} className="placeholder-line is-meta" />
          </div>
          {TARGET_PLACEHOLDER_ROWS.map((row, index) => (
            <div key={index} className={styles['node']}>
              <span
                ref={(element) => {
                  targetTileRefs.current[index] = element;
                }}
                className={styles['tile']}
              >
                <Placeholder width={18} height={18} row={index + 1} />
              </span>
              <span className={styles['row-text']}>
                <Placeholder width={row.name} row={index + 1} className="placeholder-line" />
                <Placeholder width={row.meta} row={index + 1} className="placeholder-line is-meta" />
              </span>
            </div>
          ))}
        </div>
      </div>
    </LoadingRegion>
  );
});
