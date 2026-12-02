'use client';

import { AnimatePresence, motion, useIsPresent, useReducedMotion } from 'motion/react';

import { MOTION, SPRING } from '../lib/motion';
import { cn } from '../lib/utils';

interface HeightPresenceProps {
  show: boolean;
  children: React.ReactNode;
  className?: string;
}

function HeightPresenceBody({ children, className }: Omit<HeightPresenceProps, 'show'>) {
  const present = useIsPresent();
  const reduced = useReducedMotion();
  return (
    <motion.div
      layout={false}
      initial={{ height: 0, opacity: 0 }}
      animate={{ height: 'auto', opacity: 1 }}
      exit={{
        height: 0,
        opacity: 0,
        transition: reduced
          ? { duration: 0 }
          : { height: SPRING.collapse, opacity: { duration: MOTION.default } },
      }}
      transition={
        reduced ? { duration: 0 } : { height: SPRING.expand, opacity: { duration: MOTION.default } }
      }
      aria-hidden={!present || undefined}
      inert={!present}
      className={cn('overflow-clip [overflow-clip-margin:0.25rem]', className)}
    >
      {children}
    </motion.div>
  );
}

// HeightPresence keeps a collapsing section visible and inert until its exit finishes.
export function HeightPresence({ show, children, className }: HeightPresenceProps) {
  return (
    <AnimatePresence initial={false}>
      {show ? <HeightPresenceBody className={className}>{children}</HeightPresenceBody> : null}
    </AnimatePresence>
  );
}
