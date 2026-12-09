// Code generated from Kubai Icons line style data; DO NOT EDIT.
// Source: github.com/kubai087/kubai-icons, MIT licensed; see licenses/kubai-icons.txt.

package kit

import "github.com/egoist/mygo/ui"

// iconMotionDefs holds the upstream hover motion of every line icon: the
// named parts drawn at rest and the effects that move them.
var iconMotionDefs = map[*ui.SVG]*iconMotionDef{
	IconPlus: newIconMotionDef(
		[]iconLayer{
			{key: "plus", d: `M12 3.6L12 20.4M3.6 12L20.4 12`, inner: `<path d="M12 3.6L12 20.4M3.6 12L20.4 12" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "rotate", on: []string{"plus"}, hasO: true, ox: 12, oy: 12, deg: 90},
		},
	),
	IconChevronDown: newIconMotionDef(
		[]iconLayer{
			{key: "chev", d: `M6 9.5L12 15.5L18 9.5`, inner: `<path d="M6 9.5L12 15.5L18 9.5" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "keys", on: []string{"all"}, xs: []float64{0, 0}, ys: []float64{1.6, -0.3}},
		},
	),
	IconSend: newIconMotionDef(
		[]iconLayer{
			{key: "plane", d: `M5.531 12.84C3.041 12.122 2.028 11.829 1.985 10.974C1.941 10.119 2.92 9.726 5.324 8.76L17.203 3.987C19.142 3.208 20.026 2.853 20.587 3.413C21.147 3.974 20.792 4.858 20.013 6.797L15.24 18.676C14.274 21.08 13.881 22.059 13.026 22.015C12.171 21.972 11.878 20.959 11.16 18.469L10.038 14.578C9.981 14.38 9.941 14.241 9.85 14.15C9.759 14.059 9.62 14.019 9.422 13.962Z`, inner: `<path d="M5.531 12.84C3.041 12.122 2.028 11.829 1.985 10.974C1.941 10.119 2.92 9.726 5.324 8.76L17.203 3.987C19.142 3.208 20.026 2.853 20.587 3.413C21.147 3.974 20.792 4.858 20.013 6.797L15.24 18.676C14.274 21.08 13.881 22.059 13.026 22.015C12.171 21.972 11.878 20.959 11.16 18.469L10.038 14.578C9.981 14.38 9.941 14.241 9.85 14.15C9.759 14.059 9.62 14.019 9.422 13.962Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "fold", d: `M9.9 14.1L16.5 7.5`, inner: `<path d="M9.9 14.1L16.5 7.5" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "keys", on: []string{"all"}, xs: []float64{3.5, -3.5}, ys: []float64{-3.5, 3.5}, as: []float64{0, 0}, ss: []float64{0.62, 0.62}},
		},
	),
	IconCheck: newIconMotionDef(
		[]iconLayer{
			{key: "check", d: `M3.6 11.789L9.498 17.687L20.4 5.713`, inner: `<path d="M3.6 11.789L9.498 17.687L20.4 5.713" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "draw", on: []string{"check"}},
		},
	),
	IconX: newIconMotionDef(
		[]iconLayer{
			{key: "x", d: `M5.6 5.6L18.4 18.4M18.4 5.6L5.6 18.4`, inner: `<path d="M5.6 5.6L18.4 18.4M18.4 5.6L5.6 18.4" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "rotate", on: []string{"x"}, hasO: true, ox: 12, oy: 12, deg: 90},
		},
	),
	IconStop: newIconMotionDef(
		[]iconLayer{
			{key: "sq", d: `M4.6 9.82C4.6 7.665 4.6 6.299 5.449 5.449C6.299 4.6 7.665 4.6 9.82 4.6L14.18 4.6C16.335 4.6 17.701 4.6 18.551 5.449C19.4 6.299 19.4 7.665 19.4 9.82L19.4 14.18C19.4 16.335 19.4 17.701 18.551 18.551C17.701 19.4 16.335 19.4 14.18 19.4L9.82 19.4C7.665 19.4 6.299 19.4 5.449 18.551C4.6 17.701 4.6 16.335 4.6 14.18Z`, inner: `<path d="M4.6 9.82C4.6 7.665 4.6 6.299 5.449 5.449C6.299 4.6 7.665 4.6 9.82 4.6L14.18 4.6C16.335 4.6 17.701 4.6 18.551 5.449C19.4 6.299 19.4 7.665 19.4 9.82L19.4 14.18C19.4 16.335 19.4 17.701 18.551 18.551C17.701 19.4 16.335 19.4 14.18 19.4L9.82 19.4C7.665 19.4 6.299 19.4 5.449 18.551C4.6 17.701 4.6 16.335 4.6 14.18Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "keys", on: []string{"all"}, hasO: true, ox: 12, oy: 12, ms: 240, ss: []float64{0.84}},
		},
	),
	IconLoader: newIconMotionDef(
		[]iconLayer{
			{key: "r0", d: `M12 6.9L12 2.6`, inner: `<path d="M12 6.9L12 2.6" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "r1", d: `M15.606 8.394L18.647 5.353`, inner: `<path d="M15.606 8.394L18.647 5.353" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "r2", d: `M17.1 12L21.4 12`, inner: `<path d="M17.1 12L21.4 12" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "r3", d: `M15.606 15.606L18.647 18.647`, inner: `<path d="M15.606 15.606L18.647 18.647" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "r4", d: `M12 17.1L12 21.4`, inner: `<path d="M12 17.1L12 21.4" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "r5", d: `M8.394 15.606L5.353 18.647`, inner: `<path d="M8.394 15.606L5.353 18.647" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "r6", d: `M6.9 12L2.6 12`, inner: `<path d="M6.9 12L2.6 12" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "r7", d: `M8.394 8.394L5.353 5.353`, inner: `<path d="M8.394 8.394L5.353 5.353" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "variable", on: []string{"r0", "r1", "r2", "r3", "r4", "r5", "r6", "r7"}, step: 90, mode: "iterative"},
		},
	),
	IconMessage: newIconMotionDef(
		[]iconLayer{
			{key: "bubble", d: `M2.6 11.62C2.6 8.722 2.6 6.885 3.742 5.742C4.885 4.6 6.722 4.6 9.62 4.6L14.38 4.6C17.278 4.6 19.115 4.6 20.258 5.742C21.4 6.885 21.4 8.722 21.4 11.62L21.4 12.38C21.4 15.278 21.4 17.115 20.258 18.258C19.115 19.4 17.278 19.4 14.38 19.4L3.32 19.4C3.023 19.4 2.834 19.4 2.717 19.283C2.6 19.166 2.6 18.977 2.6 18.68Z`, inner: `<path d="M2.6 11.62C2.6 8.722 2.6 6.885 3.742 5.742C4.885 4.6 6.722 4.6 9.62 4.6L14.38 4.6C17.278 4.6 19.115 4.6 20.258 5.742C21.4 6.885 21.4 8.722 21.4 11.62L21.4 12.38C21.4 15.278 21.4 17.115 20.258 18.258C19.115 19.4 17.278 19.4 14.38 19.4L3.32 19.4C3.023 19.4 2.834 19.4 2.717 19.283C2.6 19.166 2.6 18.977 2.6 18.68Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "d0", d: `M5.995 12A1.145 1.145 0 1 1 8.285 12A1.145 1.145 0 1 1 5.995 12Z`, inner: `<path d="M5.995 12A1.145 1.145 0 1 1 8.285 12A1.145 1.145 0 1 1 5.995 12Z" fill="currentColor"/>`},
			{key: "d1", d: `M10.855 12A1.145 1.145 0 1 1 13.145 12A1.145 1.145 0 1 1 10.855 12Z`, inner: `<path d="M10.855 12A1.145 1.145 0 1 1 13.145 12A1.145 1.145 0 1 1 10.855 12Z" fill="currentColor"/>`},
			{key: "d2", d: `M15.715 12A1.145 1.145 0 1 1 18.005 12A1.145 1.145 0 1 1 15.715 12Z`, inner: `<path d="M15.715 12A1.145 1.145 0 1 1 18.005 12A1.145 1.145 0 1 1 15.715 12Z" fill="currentColor"/>`},
		},
		[]iconFx{
			{kind: "variable", on: []string{"d0", "d1", "d2"}, mode: "iterative"},
		},
	),
	IconFolder: newIconMotionDef(
		[]iconLayer{
			{key: "folder", d: `M2.6 7.66C2.6 6.397 2.6 5.596 3.098 5.098C3.596 4.6 4.397 4.6 5.66 4.6L7.923 4.6C8.45 4.6 8.825 4.6 9.123 4.751C9.422 4.902 9.643 5.205 9.955 5.63L10.915 6.938C11.115 7.211 11.257 7.406 11.449 7.503C11.641 7.6 11.882 7.6 12.221 7.6L16.18 7.6C18.335 7.6 19.701 7.6 20.551 8.449C21.4 9.299 21.4 10.665 21.4 12.82L21.4 13.28C21.4 15.806 21.4 17.408 20.404 18.404C19.408 19.4 17.806 19.4 15.28 19.4L8.72 19.4C6.194 19.4 4.592 19.4 3.596 18.404C2.6 17.408 2.6 15.806 2.6 13.28Z`, inner: `<path d="M2.6 7.66C2.6 6.397 2.6 5.596 3.098 5.098C3.596 4.6 4.397 4.6 5.66 4.6L7.923 4.6C8.45 4.6 8.825 4.6 9.123 4.751C9.422 4.902 9.643 5.205 9.955 5.63L10.915 6.938C11.115 7.211 11.257 7.406 11.449 7.503C11.641 7.6 11.882 7.6 12.221 7.6L16.18 7.6C18.335 7.6 19.701 7.6 20.551 8.449C21.4 9.299 21.4 10.665 21.4 12.82L21.4 13.28C21.4 15.806 21.4 17.408 20.404 18.404C19.408 19.4 17.806 19.4 15.28 19.4L8.72 19.4C6.194 19.4 4.592 19.4 3.596 18.404C2.6 17.408 2.6 15.806 2.6 13.28Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "front", d: `M6.6 10.8L17.4 10.8`, inner: `<path d="M6.6 10.8L17.4 10.8" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "keys", on: []string{"front"}, hasO: true, ox: 12, oy: 19, ms: 300, gys: []float64{0.5}},
			{kind: "bounce", on: []string{"all"}, hasO: true, ox: 12, oy: 20, amp: 0.5},
		},
	),
	IconSparkles: newIconMotionDef(
		[]iconLayer{
			{key: "big", d: `M9.433 7.939C10.08 5.463 10.305 4.6 11 4.6C11.695 4.6 11.92 5.463 12.567 7.939L13.158 10.199C13.213 10.409 13.251 10.557 13.347 10.653C13.443 10.749 13.591 10.787 13.801 10.842L16.061 11.433C18.537 12.08 19.4 12.305 19.4 13C19.4 13.695 18.537 13.92 16.061 14.567L13.801 15.158C13.591 15.213 13.443 15.251 13.347 15.347C13.251 15.443 13.213 15.591 13.158 15.801L12.567 18.061C11.92 20.537 11.695 21.4 11 21.4C10.305 21.4 10.08 20.537 9.433 18.061L8.842 15.801C8.787 15.591 8.749 15.443 8.653 15.347C8.557 15.251 8.409 15.213 8.199 15.158L5.939 14.567C3.463 13.92 2.6 13.695 2.6 13C2.6 12.305 3.463 12.08 5.939 11.433L8.199 10.842C8.409 10.787 8.557 10.749 8.653 10.653C8.749 10.557 8.787 10.409 8.842 10.199Z`, inner: `<path d="M9.433 7.939C10.08 5.463 10.305 4.6 11 4.6C11.695 4.6 11.92 5.463 12.567 7.939L13.158 10.199C13.213 10.409 13.251 10.557 13.347 10.653C13.443 10.749 13.591 10.787 13.801 10.842L16.061 11.433C18.537 12.08 19.4 12.305 19.4 13C19.4 13.695 18.537 13.92 16.061 14.567L13.801 15.158C13.591 15.213 13.443 15.251 13.347 15.347C13.251 15.443 13.213 15.591 13.158 15.801L12.567 18.061C11.92 20.537 11.695 21.4 11 21.4C10.305 21.4 10.08 20.537 9.433 18.061L8.842 15.801C8.787 15.591 8.749 15.443 8.653 15.347C8.557 15.251 8.409 15.213 8.199 15.158L5.939 14.567C3.463 13.92 2.6 13.695 2.6 13C2.6 12.305 3.463 12.08 5.939 11.433L8.199 10.842C8.409 10.787 8.557 10.749 8.653 10.653C8.749 10.557 8.787 10.409 8.842 10.199Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "small", d: `M18.396 3.148C18.646 2.314 18.739 2 19 2C19.261 2 19.354 2.314 19.604 3.148L19.835 3.923C19.858 4 19.875 4.054 19.91 4.09C19.946 4.125 20 4.142 20.077 4.165L20.852 4.396C21.686 4.646 22 4.739 22 5C22 5.261 21.686 5.354 20.852 5.604L20.077 5.835C20 5.858 19.946 5.875 19.91 5.91C19.875 5.946 19.858 6 19.835 6.077L19.604 6.852C19.354 7.686 19.261 8 19 8C18.739 8 18.646 7.686 18.396 6.852L18.165 6.077C18.142 6 18.125 5.946 18.09 5.91C18.054 5.875 18 5.858 17.923 5.835L17.148 5.604C16.314 5.354 16 5.261 16 5C16 4.739 16.314 4.646 17.148 4.396L17.923 4.165C18 4.142 18.054 4.125 18.09 4.09C18.125 4.054 18.142 4 18.165 3.923Z`, inner: `<path d="M18.396 3.148C18.646 2.314 18.739 2 19 2C19.261 2 19.354 2.314 19.604 3.148L19.835 3.923C19.858 4 19.875 4.054 19.91 4.09C19.946 4.125 20 4.142 20.077 4.165L20.852 4.396C21.686 4.646 22 4.739 22 5C22 5.261 21.686 5.354 20.852 5.604L20.077 5.835C20 5.858 19.946 5.875 19.91 5.91C19.875 5.946 19.858 6 19.835 6.077L19.604 6.852C19.354 7.686 19.261 8 19 8C18.739 8 18.646 7.686 18.396 6.852L18.165 6.077C18.142 6 18.125 5.946 18.09 5.91C18.054 5.875 18 5.858 17.923 5.835L17.148 5.604C16.314 5.354 16 5.261 16 5C16 4.739 16.314 4.646 17.148 4.396L17.923 4.165C18 4.142 18.054 4.125 18.09 4.09C18.125 4.054 18.142 4 18.165 3.923Z" fill="currentColor"/>`},
		},
		[]iconFx{
			{kind: "keys", on: []string{"big"}, hasO: true, ox: 11, oy: 13, ss: []float64{0.82, 1.05}},
			{kind: "keys", on: []string{"small"}, hasO: true, ox: 19, oy: 5, ms: 380, ss: []float64{1.3, 0.6}},
		},
	),
	IconGear: newIconMotionDef(
		[]iconLayer{
			{key: "gear", d: `M9.323 5.537C9.235 5.573 9.147 5.487 9.181 5.399L9.899 3.519C9.964 3.348 10.102 2.988 10.384 2.794C10.665 2.6 11.05 2.6 11.234 2.6L12.766 2.6C12.95 2.6 13.335 2.6 13.616 2.794C13.898 2.988 14.036 3.348 14.101 3.519L14.819 5.399C14.853 5.487 14.765 5.573 14.677 5.537L14.677 5.537C14.589 5.501 14.588 5.377 14.674 5.338L16.511 4.517C16.679 4.442 17.03 4.285 17.367 4.347C17.703 4.409 17.975 4.682 18.105 4.811L19.189 5.895C19.318 6.025 19.591 6.297 19.653 6.633C19.715 6.97 19.558 7.321 19.483 7.489L18.662 9.326C18.623 9.412 18.499 9.411 18.463 9.323L18.463 9.323C18.427 9.235 18.513 9.147 18.601 9.181L20.481 9.899C20.652 9.964 21.012 10.102 21.206 10.384C21.4 10.665 21.4 11.05 21.4 11.234L21.4 12.766C21.4 12.95 21.4 13.335 21.206 13.616C21.012 13.898 20.652 14.036 20.481 14.101L18.601 14.819C18.513 14.853 18.427 14.765 18.463 14.677L18.463 14.677C18.499 14.589 18.623 14.588 18.662 14.674L19.483 16.511C19.558 16.679 19.715 17.03 19.653 17.367C19.591 17.703 19.318 17.975 19.189 18.105L18.105 19.189C17.975 19.318 17.703 19.591 17.367 19.653C17.03 19.715 16.679 19.558 16.511 19.483L14.674 18.662C14.588 18.623 14.589 18.499 14.677 18.463L14.677 18.463C14.765 18.427 14.853 18.513 14.819 18.601L14.101 20.481C14.036 20.652 13.898 21.012 13.616 21.206C13.335 21.4 12.95 21.4 12.766 21.4L11.234 21.4C11.05 21.4 10.665 21.4 10.384 21.206C10.102 21.012 9.964 20.652 9.899 20.481L9.181 18.601C9.147 18.513 9.235 18.427 9.323 18.463L9.323 18.463C9.411 18.499 9.412 18.623 9.326 18.662L7.489 19.483C7.321 19.558 6.97 19.715 6.633 19.653C6.297 19.591 6.025 19.318 5.895 19.189L4.811 18.105C4.682 17.975 4.409 17.703 4.347 17.367C4.285 17.03 4.442 16.679 4.517 16.511L5.338 14.674C5.377 14.588 5.501 14.589 5.537 14.677L5.537 14.677C5.573 14.765 5.487 14.853 5.399 14.819L3.519 14.101C3.348 14.036 2.988 13.898 2.794 13.616C2.6 13.335 2.6 12.95 2.6 12.766L2.6 11.234C2.6 11.05 2.6 10.665 2.794 10.384C2.988 10.102 3.348 9.964 3.519 9.899L5.399 9.181C5.487 9.147 5.573 9.235 5.537 9.323L5.537 9.323C5.501 9.411 5.377 9.412 5.338 9.326L4.517 7.489C4.442 7.321 4.285 6.97 4.347 6.633C4.409 6.297 4.682 6.025 4.811 5.895L5.895 4.811C6.025 4.682 6.297 4.409 6.633 4.347C6.97 4.285 7.321 4.442 7.489 4.517L9.326 5.338C9.412 5.377 9.411 5.501 9.323 5.537Z`, inner: `<path d="M9.323 5.537C9.235 5.573 9.147 5.487 9.181 5.399L9.899 3.519C9.964 3.348 10.102 2.988 10.384 2.794C10.665 2.6 11.05 2.6 11.234 2.6L12.766 2.6C12.95 2.6 13.335 2.6 13.616 2.794C13.898 2.988 14.036 3.348 14.101 3.519L14.819 5.399C14.853 5.487 14.765 5.573 14.677 5.537L14.677 5.537C14.589 5.501 14.588 5.377 14.674 5.338L16.511 4.517C16.679 4.442 17.03 4.285 17.367 4.347C17.703 4.409 17.975 4.682 18.105 4.811L19.189 5.895C19.318 6.025 19.591 6.297 19.653 6.633C19.715 6.97 19.558 7.321 19.483 7.489L18.662 9.326C18.623 9.412 18.499 9.411 18.463 9.323L18.463 9.323C18.427 9.235 18.513 9.147 18.601 9.181L20.481 9.899C20.652 9.964 21.012 10.102 21.206 10.384C21.4 10.665 21.4 11.05 21.4 11.234L21.4 12.766C21.4 12.95 21.4 13.335 21.206 13.616C21.012 13.898 20.652 14.036 20.481 14.101L18.601 14.819C18.513 14.853 18.427 14.765 18.463 14.677L18.463 14.677C18.499 14.589 18.623 14.588 18.662 14.674L19.483 16.511C19.558 16.679 19.715 17.03 19.653 17.367C19.591 17.703 19.318 17.975 19.189 18.105L18.105 19.189C17.975 19.318 17.703 19.591 17.367 19.653C17.03 19.715 16.679 19.558 16.511 19.483L14.674 18.662C14.588 18.623 14.589 18.499 14.677 18.463L14.677 18.463C14.765 18.427 14.853 18.513 14.819 18.601L14.101 20.481C14.036 20.652 13.898 21.012 13.616 21.206C13.335 21.4 12.95 21.4 12.766 21.4L11.234 21.4C11.05 21.4 10.665 21.4 10.384 21.206C10.102 21.012 9.964 20.652 9.899 20.481L9.181 18.601C9.147 18.513 9.235 18.427 9.323 18.463L9.323 18.463C9.411 18.499 9.412 18.623 9.326 18.662L7.489 19.483C7.321 19.558 6.97 19.715 6.633 19.653C6.297 19.591 6.025 19.318 5.895 19.189L4.811 18.105C4.682 17.975 4.409 17.703 4.347 17.367C4.285 17.03 4.442 16.679 4.517 16.511L5.338 14.674C5.377 14.588 5.501 14.589 5.537 14.677L5.537 14.677C5.573 14.765 5.487 14.853 5.399 14.819L3.519 14.101C3.348 14.036 2.988 13.898 2.794 13.616C2.6 13.335 2.6 12.95 2.6 12.766L2.6 11.234C2.6 11.05 2.6 10.665 2.794 10.384C2.988 10.102 3.348 9.964 3.519 9.899L5.399 9.181C5.487 9.147 5.573 9.235 5.537 9.323L5.537 9.323C5.501 9.411 5.377 9.412 5.338 9.326L4.517 7.489C4.442 7.321 4.285 6.97 4.347 6.633C4.409 6.297 4.682 6.025 4.811 5.895L5.895 4.811C6.025 4.682 6.297 4.409 6.633 4.347C6.97 4.285 7.321 4.442 7.489 4.517L9.326 5.338C9.412 5.377 9.411 5.501 9.323 5.537Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "hole", d: `M8.575 12A3.4250000000000003 3.4250000000000003 0 1 1 15.425 12A3.4250000000000003 3.4250000000000003 0 1 1 8.575 12Z`, inner: `<path d="M8.575 12A3.4250000000000003 3.4250000000000003 0 1 1 15.425 12A3.4250000000000003 3.4250000000000003 0 1 1 8.575 12Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "rotate", on: []string{"all"}, deg: 90},
		},
	),
	IconHand: newIconMotionDef(
		[]iconLayer{
			{key: "hand", d: `M8 12.757V6.5A1.5 1.5 0 0 1 11 6.5V5.5A1.5 1.5 0 0 1 14 5.5V6.5A1.5 1.5 0 0 1 17 6.5V8.5A1.5 1.5 0 0 1 20 8.5V14A6 6 0 0 1 14 20H11L4.438 13.438A1.5 1.5 0 0 1 6.559 11.317Z`, inner: `<path d="M8 12.757V6.5A1.5 1.5 0 0 1 11 6.5V5.5A1.5 1.5 0 0 1 14 5.5V6.5A1.5 1.5 0 0 1 17 6.5V8.5A1.5 1.5 0 0 1 20 8.5V14A6 6 0 0 1 14 20H11L4.438 13.438A1.5 1.5 0 0 1 6.559 11.317Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "gaps", d: `M11 6.5L11 12M14 6.5L14 12M17 8.5L17 12`, inner: `<path d="M11 6.5L11 12M14 6.5L14 12M17 8.5L17 12" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "wiggle", on: []string{"all"}, hasO: true, ox: 12, oy: 21, deg: 9, hz: 2.6},
		},
	),
	IconShieldHalf: newIconMotionDef(
		[]iconLayer{
			{key: "shield", d: `M4.6 6A3.4 3.4 0 0 1 8 2.6H16A3.4 3.4 0 0 1 19.4 6V11.5A10.322 10.322 0 0 1 12 21.4A10.322 10.322 0 0 1 4.6 11.5Z`, inner: `<path d="M4.6 6A3.4 3.4 0 0 1 8 2.6H16A3.4 3.4 0 0 1 19.4 6V11.5A10.322 10.322 0 0 1 12 21.4A10.322 10.322 0 0 1 4.6 11.5Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "half", d: `M12 2.6L12 21.4`, inner: `<path d="M12 2.6L12 21.4" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "draw", on: []string{"half"}},
		},
	),
	IconCircleAlert: newIconMotionDef(
		[]iconLayer{
			{key: "ring", d: `M2.6 12A9.4 9.4 0 1 1 21.4 12A9.4 9.4 0 1 1 2.6 12Z`, inner: `<path d="M2.6 12A9.4 9.4 0 1 1 21.4 12A9.4 9.4 0 1 1 2.6 12Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "stem", d: `M12 5.7L12 13.7`, inner: `<path d="M12 5.7L12 13.7" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "dot", d: `M10.833 17.95A1.167 1.167 0 1 1 13.167 17.95A1.167 1.167 0 1 1 10.833 17.95Z`, inner: `<path d="M10.833 17.95A1.167 1.167 0 1 1 13.167 17.95A1.167 1.167 0 1 1 10.833 17.95Z" fill="currentColor"/>`},
		},
		[]iconFx{
			{kind: "shake", on: []string{"stem", "dot"}, xs: []float64{0.8}},
		},
	),
	IconPaperclip: newIconMotionDef(
		[]iconLayer{
			{key: "clip", d: `M14 8V15A2 2 0 0 1 10 15V6.6A4 4 0 0 1 18 6.6V15A6.4 6.4 0 0 1 5.2 15V6.1`, inner: `<path d="M14 8V15A2 2 0 0 1 10 15V6.6A4 4 0 0 1 18 6.6V15A6.4 6.4 0 0 1 5.2 15V6.1" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "keys", on: []string{"all"}, ys: []float64{1.2, -0.3}},
		},
	),
	IconTerminal: newIconMotionDef(
		[]iconLayer{
			{key: "window", d: `M2.6 10.72C2.6 8.194 2.6 6.592 3.596 5.596C4.592 4.6 6.194 4.6 8.72 4.6L15.28 4.6C17.806 4.6 19.408 4.6 20.404 5.596C21.4 6.592 21.4 8.194 21.4 10.72L21.4 13.28C21.4 15.806 21.4 17.408 20.404 18.404C19.408 19.4 17.806 19.4 15.28 19.4L8.72 19.4C6.194 19.4 4.592 19.4 3.596 18.404C2.6 17.408 2.6 15.806 2.6 13.28Z`, inner: `<path d="M2.6 10.72C2.6 8.194 2.6 6.592 3.596 5.596C4.592 4.6 6.194 4.6 8.72 4.6L15.28 4.6C17.806 4.6 19.408 4.6 20.404 5.596C21.4 6.592 21.4 8.194 21.4 10.72L21.4 13.28C21.4 15.806 21.4 17.408 20.404 18.404C19.408 19.4 17.806 19.4 15.28 19.4L8.72 19.4C6.194 19.4 4.592 19.4 3.596 18.404C2.6 17.408 2.6 15.806 2.6 13.28Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "prompt", d: `M7 9L10 12L7 15`, inner: `<path d="M7 9L10 12L7 15" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "cursor", d: `M12.5 15L16.5 15`, inner: `<path d="M12.5 15L16.5 15" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "keys", on: []string{"cursor"}, ms: 720, as: []float64{0, 1, 0, 1}},
		},
	),
	IconFeather: newIconMotionDef(
		[]iconLayer{
			{key: "vane", d: `M7.76 19.4C6.868 19.4 6.303 19.4 5.951 19.049C5.6 18.697 5.6 18.132 5.6 17.24L5.6 12.044C5.6 11.613 5.6 11.301 5.707 11.044C5.813 10.787 6.033 10.567 6.338 10.262L13.565 3.035C13.567 3.033 13.787 2.813 14.044 2.707C14.301 2.6 14.613 2.6 14.615 2.6L14.615 2.6C14.635 2.6 17.651 2.6 19.525 4.475C21.4 6.349 21.4 9.365 21.4 9.385L21.4 10.359C21.4 10.441 21.4 10.727 21.31 10.966C21.219 11.205 21.031 11.419 20.976 11.481L14.753 18.546C14.442 18.898 14.219 19.152 13.944 19.276C13.669 19.4 13.332 19.4 12.862 19.4Z`, inner: `<path d="M7.76 19.4C6.868 19.4 6.303 19.4 5.951 19.049C5.6 18.697 5.6 18.132 5.6 17.24L5.6 12.044C5.6 11.613 5.6 11.301 5.707 11.044C5.813 10.787 6.033 10.567 6.338 10.262L13.565 3.035C13.567 3.033 13.787 2.813 14.044 2.707C14.301 2.6 14.613 2.6 14.615 2.6L14.615 2.6C14.635 2.6 17.651 2.6 19.525 4.475C21.4 6.349 21.4 9.365 21.4 9.385L21.4 10.359C21.4 10.441 21.4 10.727 21.31 10.966C21.219 11.205 21.031 11.419 20.976 11.481L14.753 18.546C14.442 18.898 14.219 19.152 13.944 19.276C13.669 19.4 13.332 19.4 12.862 19.4Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "quill", d: `M2.42 21.58L5.42 16.58`, inner: `<path d="M2.42 21.58L5.42 16.58" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "rachis", d: `M5.42 16.58L16 8`, inner: `<path d="M5.42 16.58L16 8" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "barb", d: `M11.4 11.7L13.9 14.8`, inner: `<path d="M11.4 11.7L13.9 14.8" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "keys", on: []string{"all"}, hasO: true, ox: 12, oy: 12, ms: 640, ys: []float64{0.5, 0.2, 0}, rs: []float64{-5, 4, -1.5}},
		},
	),
	IconBrain: newIconMotionDef(
		[]iconLayer{
			{key: "brain", d: `M12 18.778A4.15 4.15 0 0 1 4.495 15.234A4.15 4.15 0 0 1 4.818 8.077A4.15 4.15 0 0 1 12 4.169A4.15 4.15 0 0 1 19.182 8.077A4.15 4.15 0 0 1 19.505 15.234A4.15 4.15 0 0 1 12 18.778Z`, inner: `<path d="M12 18.778A4.15 4.15 0 0 1 4.495 15.234A4.15 4.15 0 0 1 4.818 8.077A4.15 4.15 0 0 1 12 4.169A4.15 4.15 0 0 1 19.182 8.077A4.15 4.15 0 0 1 19.505 15.234A4.15 4.15 0 0 1 12 18.778Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "folds", d: `M12 4.169L12 18.778M4.495 15.234L7.245 14.484M19.505 15.234L16.755 14.484`, inner: `<path d="M12 4.169L12 18.778M4.495 15.234L7.245 14.484M19.505 15.234L16.755 14.484" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "beat", on: []string{"all"}, hasO: true, ox: 12, oy: 12, amp: 0.07},
		},
	),
	IconFileLines: newIconMotionDef(
		[]iconLayer{
			{key: "page", d: `M4.6 8.72C4.6 6.194 4.6 4.592 5.596 3.596C6.592 2.6 8.194 2.6 10.72 2.6L13.28 2.6C15.806 2.6 17.408 2.6 18.404 3.596C19.4 4.592 19.4 6.194 19.4 8.72L19.4 15.28C19.4 17.806 19.4 19.408 18.404 20.404C17.408 21.4 15.806 21.4 13.28 21.4L10.72 21.4C8.194 21.4 6.592 21.4 5.596 20.404C4.6 19.408 4.6 17.806 4.6 15.28Z`, inner: `<path d="M4.6 8.72C4.6 6.194 4.6 4.592 5.596 3.596C6.592 2.6 8.194 2.6 10.72 2.6L13.28 2.6C15.806 2.6 17.408 2.6 18.404 3.596C19.4 4.592 19.4 6.194 19.4 8.72L19.4 15.28C19.4 17.806 19.4 19.408 18.404 20.404C17.408 21.4 15.806 21.4 13.28 21.4L10.72 21.4C8.194 21.4 6.592 21.4 5.596 20.404C4.6 19.408 4.6 17.806 4.6 15.28Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "l1", d: `M7.8 8L16.2 8`, inner: `<path d="M7.8 8L16.2 8" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "l2", d: `M7.8 12L16.2 12`, inner: `<path d="M7.8 12L16.2 12" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "l3", d: `M7.8 16L12.42 16`, inner: `<path d="M7.8 16L12.42 16" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "draw", on: []string{"l1", "l2", "l3"}},
		},
	),
	IconBlocks: newIconMotionDef(
		[]iconLayer{
			{key: "base", d: `M3.6 9.22C3.6 8.551 3.6 8.127 3.864 7.864C4.127 7.6 4.551 7.6 5.22 7.6L7.78 7.6C8.449 7.6 8.873 7.6 9.136 7.864C9.4 8.127 9.4 8.551 9.4 9.22L9.4 14.6L14.78 14.6C15.449 14.6 15.873 14.6 16.136 14.864C16.4 15.127 16.4 15.551 16.4 16.22L16.4 18.78C16.4 19.449 16.4 19.873 16.136 20.136C15.873 20.4 15.449 20.4 14.78 20.4L5.22 20.4C4.551 20.4 4.127 20.4 3.864 20.136C3.6 19.873 3.6 19.449 3.6 18.78Z`, inner: `<path d="M3.6 9.22C3.6 8.551 3.6 8.127 3.864 7.864C4.127 7.6 4.551 7.6 5.22 7.6L7.78 7.6C8.449 7.6 8.873 7.6 9.136 7.864C9.4 8.127 9.4 8.551 9.4 9.22L9.4 14.6L14.78 14.6C15.449 14.6 15.873 14.6 16.136 14.864C16.4 15.127 16.4 15.551 16.4 16.22L16.4 18.78C16.4 19.449 16.4 19.873 16.136 20.136C15.873 20.4 15.449 20.4 14.78 20.4L5.22 20.4C4.551 20.4 4.127 20.4 3.864 20.136C3.6 19.873 3.6 19.449 3.6 18.78Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "seams", d: `M3.6 14.6L9.4 14.6M9.4 14.6L9.4 20.4`, inner: `<path d="M3.6 14.6L9.4 14.6M9.4 14.6L9.4 20.4" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "block", d: `M14.6 5.22C14.6 4.551 14.6 4.127 14.864 3.864C15.127 3.6 15.551 3.6 16.22 3.6L18.78 3.6C19.449 3.6 19.873 3.6 20.136 3.864C20.4 4.127 20.4 4.551 20.4 5.22L20.4 7.78C20.4 8.449 20.4 8.873 20.136 9.136C19.873 9.4 19.449 9.4 18.78 9.4L16.22 9.4C15.551 9.4 15.127 9.4 14.864 9.136C14.6 8.873 14.6 8.449 14.6 7.78Z`, inner: `<path d="M14.6 5.22C14.6 4.551 14.6 4.127 14.864 3.864C15.127 3.6 15.551 3.6 16.22 3.6L18.78 3.6C19.449 3.6 19.873 3.6 20.136 3.864C20.4 4.127 20.4 4.551 20.4 5.22L20.4 7.78C20.4 8.449 20.4 8.873 20.136 9.136C19.873 9.4 19.449 9.4 18.78 9.4L16.22 9.4C15.551 9.4 15.127 9.4 14.864 9.136C14.6 8.873 14.6 8.449 14.6 7.78Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "keys", on: []string{"block"}, ms: 300, xs: []float64{-1.2, 0.2}, ys: []float64{1.2, -0.2}},
		},
	),
	IconFile: newIconMotionDef(
		[]iconLayer{
			{key: "page", d: `M4.6 8.72C4.6 6.194 4.6 4.592 5.596 3.596C6.592 2.6 8.194 2.6 10.72 2.6L13.28 2.6C15.806 2.6 17.408 2.6 18.404 3.596C19.4 4.592 19.4 6.194 19.4 8.72L19.4 15.28C19.4 17.806 19.4 19.408 18.404 20.404C17.408 21.4 15.806 21.4 13.28 21.4L10.72 21.4C8.194 21.4 6.592 21.4 5.596 20.404C4.6 19.408 4.6 17.806 4.6 15.28Z`, inner: `<path d="M4.6 8.72C4.6 6.194 4.6 4.592 5.596 3.596C6.592 2.6 8.194 2.6 10.72 2.6L13.28 2.6C15.806 2.6 17.408 2.6 18.404 3.596C19.4 4.592 19.4 6.194 19.4 8.72L19.4 15.28C19.4 17.806 19.4 19.408 18.404 20.404C17.408 21.4 15.806 21.4 13.28 21.4L10.72 21.4C8.194 21.4 6.592 21.4 5.596 20.404C4.6 19.408 4.6 17.806 4.6 15.28Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "bounce", on: []string{"all"}, hasO: true, ox: 12, oy: 22, amp: 0.9},
		},
	),
	IconFileImage: newIconMotionDef(
		[]iconLayer{
			{key: "page", d: `M4.6 8.72C4.6 6.194 4.6 4.592 5.596 3.596C6.592 2.6 8.194 2.6 10.72 2.6L13.28 2.6C15.806 2.6 17.408 2.6 18.404 3.596C19.4 4.592 19.4 6.194 19.4 8.72L19.4 15.28C19.4 17.806 19.4 19.408 18.404 20.404C17.408 21.4 15.806 21.4 13.28 21.4L10.72 21.4C8.194 21.4 6.592 21.4 5.596 20.404C4.6 19.408 4.6 17.806 4.6 15.28Z`, inner: `<path d="M4.6 8.72C4.6 6.194 4.6 4.592 5.596 3.596C6.592 2.6 8.194 2.6 10.72 2.6L13.28 2.6C15.806 2.6 17.408 2.6 18.404 3.596C19.4 4.592 19.4 6.194 19.4 8.72L19.4 15.28C19.4 17.806 19.4 19.408 18.404 20.404C17.408 21.4 15.806 21.4 13.28 21.4L10.72 21.4C8.194 21.4 6.592 21.4 5.596 20.404C4.6 19.408 4.6 17.806 4.6 15.28Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "hill", d: `M8.827 21.4A12.11 12.11 0 0 1 19.4 13.975`, inner: `<path d="M8.827 21.4A12.11 12.11 0 0 1 19.4 13.975" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "sun", d: `M8.362 9A1.238 1.238 0 1 1 10.838 9A1.238 1.238 0 1 1 8.362 9Z`, inner: `<path d="M8.362 9A1.238 1.238 0 1 1 10.838 9A1.238 1.238 0 1 1 8.362 9Z" fill="currentColor"/>`},
		},
		[]iconFx{
			{kind: "keys", on: []string{"sun"}, ys: []float64{3, 3, 0}, as: []float64{0, 0, 1}},
		},
	),
	IconBulb: newIconMotionDef(
		[]iconLayer{
			{key: "bulb", d: `M9 18.4V13.58A5.9 5.9 0 1 1 15 13.58V18.4A3 3 0 0 1 9 18.4Z`, inner: `<path d="M9 18.4V13.58A5.9 5.9 0 1 1 15 13.58V18.4A3 3 0 0 1 9 18.4Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "seam", d: `M9 16L15 16`, inner: `<path d="M9 16L15 16" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "keys", on: []string{"all"}, hasO: true, ox: 12, oy: 9, ms: 360, ss: []float64{1.08, 0.97}},
		},
	),
	IconListCheck: newIconMotionDef(
		[]iconLayer{
			{key: "c1", d: `M4 7L5.7 8.7L8.4 4.8`, inner: `<path d="M4 7L5.7 8.7L8.4 4.8" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "c2", d: `M4 17L5.7 18.7L8.4 14.8`, inner: `<path d="M4 17L5.7 18.7L8.4 14.8" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "l0", d: `M11.6 4L20.4 4`, inner: `<path d="M11.6 4L20.4 4" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "l1", d: `M11.6 9L20.4 9`, inner: `<path d="M11.6 9L20.4 9" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "l2", d: `M11.6 14L20.4 14`, inner: `<path d="M11.6 14L20.4 14" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "l3", d: `M11.6 19L20.4 19`, inner: `<path d="M11.6 19L20.4 19" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "draw", on: []string{"c1", "c2"}, stagger: 220},
		},
	),
	IconSun: newIconMotionDef(
		[]iconLayer{
			{key: "core", d: `M7.85 12A4.15 4.15 0 1 1 16.15 12A4.15 4.15 0 1 1 7.85 12Z`, inner: `<path d="M7.85 12A4.15 4.15 0 1 1 16.15 12A4.15 4.15 0 1 1 7.85 12Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "rays", d: `M19.9 12L21.4 12M17.586 17.586L18.647 18.647M12 19.9L12 21.4M6.414 17.586L5.353 18.647M4.1 12L2.6 12M6.414 6.414L5.353 5.353M12 4.1L12 2.6M17.586 6.414L18.647 5.353`, inner: `<path d="M19.9 12L21.4 12M17.586 17.586L18.647 18.647M12 19.9L12 21.4M6.414 17.586L5.353 18.647M4.1 12L2.6 12M6.414 6.414L5.353 5.353M12 4.1L12 2.6M17.586 6.414L18.647 5.353" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "rotate", on: []string{"rays"}, deg: 45},
			{kind: "keys", on: []string{"core"}, hasO: true, ox: 12, oy: 12, ss: []float64{0.86, 1}},
		},
	),
	IconPanelLeftClose: newIconMotionDef(
		[]iconLayer{
			{key: "frame", d: `M2.6 10.72C2.6 8.194 2.6 6.592 3.596 5.596C4.592 4.6 6.194 4.6 8.72 4.6L15.28 4.6C17.806 4.6 19.408 4.6 20.404 5.596C21.4 6.592 21.4 8.194 21.4 10.72L21.4 13.28C21.4 15.806 21.4 17.408 20.404 18.404C19.408 19.4 17.806 19.4 15.28 19.4L8.72 19.4C6.194 19.4 4.592 19.4 3.596 18.404C2.6 17.408 2.6 15.806 2.6 13.28Z`, inner: `<path d="M2.6 10.72C2.6 8.194 2.6 6.592 3.596 5.596C4.592 4.6 6.194 4.6 8.72 4.6L15.28 4.6C17.806 4.6 19.408 4.6 20.404 5.596C21.4 6.592 21.4 8.194 21.4 10.72L21.4 13.28C21.4 15.806 21.4 17.408 20.404 18.404C19.408 19.4 17.806 19.4 15.28 19.4L8.72 19.4C6.194 19.4 4.592 19.4 3.596 18.404C2.6 17.408 2.6 15.806 2.6 13.28Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "v", d: `M9 5.2L9 18.8`, inner: `<path d="M9 5.2L9 18.8" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "chev", d: `M16.5 9L13.5 12L16.5 15`, inner: `<path d="M16.5 9L13.5 12L16.5 15" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "keys", on: []string{"v"}, xs: []float64{-3.5, 0.3}},
			{kind: "keys", on: []string{"chev"}, xs: []float64{-1.2, 0.2}},
		},
	),
	IconPanelLeftOpen: newIconMotionDef(
		[]iconLayer{
			{key: "frame", d: `M2.6 10.72C2.6 8.194 2.6 6.592 3.596 5.596C4.592 4.6 6.194 4.6 8.72 4.6L15.28 4.6C17.806 4.6 19.408 4.6 20.404 5.596C21.4 6.592 21.4 8.194 21.4 10.72L21.4 13.28C21.4 15.806 21.4 17.408 20.404 18.404C19.408 19.4 17.806 19.4 15.28 19.4L8.72 19.4C6.194 19.4 4.592 19.4 3.596 18.404C2.6 17.408 2.6 15.806 2.6 13.28Z`, inner: `<path d="M2.6 10.72C2.6 8.194 2.6 6.592 3.596 5.596C4.592 4.6 6.194 4.6 8.72 4.6L15.28 4.6C17.806 4.6 19.408 4.6 20.404 5.596C21.4 6.592 21.4 8.194 21.4 10.72L21.4 13.28C21.4 15.806 21.4 17.408 20.404 18.404C19.408 19.4 17.806 19.4 15.28 19.4L8.72 19.4C6.194 19.4 4.592 19.4 3.596 18.404C2.6 17.408 2.6 15.806 2.6 13.28Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "v", d: `M9 5.2L9 18.8`, inner: `<path d="M9 5.2L9 18.8" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "chev", d: `M13.5 15L16.5 12L13.5 9`, inner: `<path d="M13.5 15L16.5 12L13.5 9" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "from", on: []string{"v"}, xs: []float64{-4}},
			{kind: "keys", on: []string{"chev"}, xs: []float64{1.2, -0.2}},
		},
	),
	IconPanelRightClose: newIconMotionDef(
		[]iconLayer{
			{key: "frame", d: `M2.6 10.72C2.6 8.194 2.6 6.592 3.596 5.596C4.592 4.6 6.194 4.6 8.72 4.6L15.28 4.6C17.806 4.6 19.408 4.6 20.404 5.596C21.4 6.592 21.4 8.194 21.4 10.72L21.4 13.28C21.4 15.806 21.4 17.408 20.404 18.404C19.408 19.4 17.806 19.4 15.28 19.4L8.72 19.4C6.194 19.4 4.592 19.4 3.596 18.404C2.6 17.408 2.6 15.806 2.6 13.28Z`, inner: `<path d="M2.6 10.72C2.6 8.194 2.6 6.592 3.596 5.596C4.592 4.6 6.194 4.6 8.72 4.6L15.28 4.6C17.806 4.6 19.408 4.6 20.404 5.596C21.4 6.592 21.4 8.194 21.4 10.72L21.4 13.28C21.4 15.806 21.4 17.408 20.404 18.404C19.408 19.4 17.806 19.4 15.28 19.4L8.72 19.4C6.194 19.4 4.592 19.4 3.596 18.404C2.6 17.408 2.6 15.806 2.6 13.28Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "v", d: `M15 5.2L15 18.8`, inner: `<path d="M15 5.2L15 18.8" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "chev", d: `M7.5 9L10.5 12L7.5 15`, inner: `<path d="M7.5 9L10.5 12L7.5 15" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "keys", on: []string{"v"}, xs: []float64{3.5, -0.3}},
			{kind: "keys", on: []string{"chev"}, xs: []float64{1.2, -0.2}},
		},
	),
	IconPanelRightOpen: newIconMotionDef(
		[]iconLayer{
			{key: "frame", d: `M2.6 10.72C2.6 8.194 2.6 6.592 3.596 5.596C4.592 4.6 6.194 4.6 8.72 4.6L15.28 4.6C17.806 4.6 19.408 4.6 20.404 5.596C21.4 6.592 21.4 8.194 21.4 10.72L21.4 13.28C21.4 15.806 21.4 17.408 20.404 18.404C19.408 19.4 17.806 19.4 15.28 19.4L8.72 19.4C6.194 19.4 4.592 19.4 3.596 18.404C2.6 17.408 2.6 15.806 2.6 13.28Z`, inner: `<path d="M2.6 10.72C2.6 8.194 2.6 6.592 3.596 5.596C4.592 4.6 6.194 4.6 8.72 4.6L15.28 4.6C17.806 4.6 19.408 4.6 20.404 5.596C21.4 6.592 21.4 8.194 21.4 10.72L21.4 13.28C21.4 15.806 21.4 17.408 20.404 18.404C19.408 19.4 17.806 19.4 15.28 19.4L8.72 19.4C6.194 19.4 4.592 19.4 3.596 18.404C2.6 17.408 2.6 15.806 2.6 13.28Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "v", d: `M15 5.2L15 18.8`, inner: `<path d="M15 5.2L15 18.8" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "chev", d: `M10.5 15L7.5 12L10.5 9`, inner: `<path d="M10.5 15L7.5 12L10.5 9" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "from", on: []string{"v"}, xs: []float64{4}},
			{kind: "keys", on: []string{"chev"}, xs: []float64{-1.2, 0.2}},
		},
	),
	IconCopy: newIconMotionDef(
		[]iconLayer{
			{key: "back", d: `M4 8.05C4 6.378 4 5.318 4.659 4.659C5.318 4 6.378 4 8.05 4L10.95 4C12.622 4 13.682 4 14.341 4.659C15 5.318 15 6.378 15 8.05L15 10.95C15 12.622 15 13.682 14.341 14.341C13.682 15 12.622 15 10.95 15L8.05 15C6.378 15 5.318 15 4.659 14.341C4 13.682 4 12.622 4 10.95Z`, inner: `<path d="M4 8.05C4 6.378 4 5.318 4.659 4.659C5.318 4 6.378 4 8.05 4L10.95 4C12.622 4 13.682 4 14.341 4.659C15 5.318 15 6.378 15 8.05L15 10.95C15 12.622 15 13.682 14.341 14.341C13.682 15 12.622 15 10.95 15L8.05 15C6.378 15 5.318 15 4.659 14.341C4 13.682 4 12.622 4 10.95Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "front", d: `M9 13.05C9 11.378 9 10.318 9.659 9.659C10.318 9 11.378 9 13.05 9L15.95 9C17.622 9 18.682 9 19.341 9.659C20 10.318 20 11.378 20 13.05L20 15.95C20 17.622 20 18.682 19.341 19.341C18.682 20 17.622 20 15.95 20L13.05 20C11.378 20 10.318 20 9.659 19.341C9 18.682 9 17.622 9 15.95Z`, inner: `<path d="M9 13.05C9 11.378 9 10.318 9.659 9.659C10.318 9 11.378 9 13.05 9L15.95 9C17.622 9 18.682 9 19.341 9.659C20 10.318 20 11.378 20 13.05L20 15.95C20 17.622 20 18.682 19.341 19.341C18.682 20 17.622 20 15.95 20L13.05 20C11.378 20 10.318 20 9.659 19.341C9 18.682 9 17.622 9 15.95Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "keys", on: []string{"front"}, xs: []float64{1}, ys: []float64{1}},
			{kind: "keys", on: []string{"back"}, xs: []float64{-0.9}, ys: []float64{-0.9}},
		},
	),
	IconPencil: newIconMotionDef(
		[]iconLayer{
			{key: "pencil", d: `M6.049 20.061C4.584 20.655 3.919 20.925 3.497 20.503C3.075 20.081 3.345 19.416 3.939 17.951L4.621 16.267L16.996 3.893C17.206 3.683 17.806 3.083 18.551 3.083C19.297 3.083 19.897 3.683 20.107 3.893L20.107 3.893C20.317 4.103 20.917 4.703 20.917 5.449C20.917 6.194 20.317 6.794 20.107 7.004L7.733 19.379Z`, inner: `<path d="M6.049 20.061C4.584 20.655 3.919 20.925 3.497 20.503C3.075 20.081 3.345 19.416 3.939 17.951L4.621 16.267L16.996 3.893C17.206 3.683 17.806 3.083 18.551 3.083C19.297 3.083 19.897 3.683 20.107 3.893L20.107 3.893C20.317 4.103 20.917 4.703 20.917 5.449C20.917 6.194 20.317 6.794 20.107 7.004L7.733 19.379Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "band", d: `M15.794 5.095L18.905 8.206`, inner: `<path d="M15.794 5.095L18.905 8.206" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "orbit", on: []string{"all"}, radius: 0.8, turns: 2},
		},
	),
	IconMicrophone: newIconMotionDef(
		[]iconLayer{
			{key: "capsule", d: `M9.4 6.5C9.4 5.065 10.564 3.9 12 3.9C13.436 3.9 14.6 5.065 14.6 6.5L14.6 12C14.6 13.435 13.436 14.6 12 14.6C10.564 14.6 9.4 13.435 9.4 12Z`, inner: `<path d="M9.4 6.5C9.4 5.065 10.564 3.9 12 3.9C13.436 3.9 14.6 5.065 14.6 6.5L14.6 12C14.6 13.435 13.436 14.6 12 14.6C10.564 14.6 9.4 13.435 9.4 12Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "cradle", d: `M5.6 11.6C5.6 15.135 8.465 18 12 18C15.535 18 18.4 15.135 18.4 11.6`, inner: `<path d="M5.6 11.6C5.6 15.135 8.465 18 12 18C15.535 18 18.4 15.135 18.4 11.6" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "stem", d: `M12 18L12 20.4`, inner: `<path d="M12 18L12 20.4" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "keys", on: []string{"capsule"}, ys: []float64{-1.4, 0.3}},
		},
	),
	IconArchive: newIconMotionDef(
		[]iconLayer{
			{key: "box", d: `M5 8V17.5A2.5 2.5 0 0 0 7.5 20H16.5A2.5 2.5 0 0 0 19 17.5V8`, inner: `<path d="M5 8V17.5A2.5 2.5 0 0 0 7.5 20H16.5A2.5 2.5 0 0 0 19 17.5V8" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "slot", d: `M10 13L14 13`, inner: `<path d="M10 13L14 13" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
			{key: "lid", d: `M4 6C4 5.321 4 4.732 4.366 4.366C4.732 4 5.321 4 6 4L18 4C18.679 4 19.268 4 19.634 4.366C20 4.732 20 5.321 20 6L20 6C20 6.679 20 7.268 19.634 7.634C19.268 8 18.679 8 18 8L6 8C5.321 8 4.732 8 4.366 7.634C4 7.268 4 6.679 4 6Z`, inner: `<path d="M4 6C4 5.321 4 4.732 4.366 4.366C4.732 4 5.321 4 6 4L18 4C18.679 4 19.268 4 19.634 4.366C20 4.732 20 5.321 20 6L20 6C20 6.679 20 7.268 19.634 7.634C19.268 8 18.679 8 18 8L6 8C5.321 8 4.732 8 4.366 7.634C4 7.268 4 6.679 4 6Z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" pathLength="1"/>`},
		},
		[]iconFx{
			{kind: "keys", on: []string{"lid"}, ys: []float64{-1.6, 0.3}, ms: 300},
		},
	),
}
