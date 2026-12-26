import { describe, expect, it } from 'vitest';
import { stackSegments } from './stack';

describe('stackSegments', () => {
    it('puts every edge on a whole pixel with a gap between segments', () => {
        expect(stackSegments([10, 5], 3.33, 100.4)).toEqual([
            { top: 67, height: 33, last: false },
            { top: 50, height: 15, last: true },
        ]);
    });

    it('rounds the last segment that is drawn, not the last series', () => {
        expect(stackSegments([10, 0, 5, 0.1], 2, 100)).toEqual([
            { top: 80, height: 20, last: false },
            null,
            { top: 70, height: 8, last: true },
            null,
        ]);
    });

    it('gives the pixels of a slice that is too thin to the next one', () => {
        const [first, thin, next] = stackSegments([10, 1, 10], 2, 100);
        expect(first).toEqual({ top: 80, height: 20, last: false });
        expect(thin).toBeNull();
        expect(next).toEqual({ top: 58, height: 20, last: true });
    });

    it('still marks a bar whose total is under a pixel, and leaves an empty one out', () => {
        expect(stackSegments([0.1, 0.2], 1, 100)).toEqual([null, { top: 99, height: 1, last: true }]);
        expect(stackSegments([0, 0], 1, 100)).toEqual([null, null]);
    });
});
