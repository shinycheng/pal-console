<template>
  <svg class="land" viewBox="0 0 760 460" fill="none" preserveAspectRatio="xMidYMid slice" aria-hidden="true">
    <defs>
      <linearGradient id="sky" x2=".15" y2="1">
        <stop stop-color="#7acabe" />
        <stop offset=".58" stop-color="#d5eac5" />
        <stop offset="1" stop-color="#ffdb9c" />
      </linearGradient>
      <linearGradient id="sea" x2=".04" y2="1">
        <stop stop-color="#cce8c2" />
        <stop offset="1" stop-color="#43b19c" />
      </linearGradient>
      <linearGradient id="foothill" x2=".3" y2="1">
        <stop stop-color="#217e70" />
        <stop offset="1" stop-color="#115951" />
      </linearGradient>
      <g id="pine">
        <path fill="currentColor" d="M-2 0v-12h-13l9-13h-6l9-16h-5L0-60l9 19H4l9 16H7l9 13H3V0z" />
        <path d="m0-60-8 19h5l-9 16h6l-9 13H0" fill="#b6dc9a" opacity=".15" />
      </g>
      <g id="ruin">
        <path d="M0 0v-85l13-6v28h5v-52l10-4 14 8v49h5v-38l14-4v94z" fill="#508e78" />
        <path d="m28-119 14 8v49h5v-38l7-2v92H27z" fill="#2c7669" />
        <path d="M12-28h33v-20L29-60 12-48z" fill="#bee2c6" />
        <path d="m20-116 9 5 10-4-11-5z" fill="#97b17f" />
      </g>
    </defs>
    <path fill="url(#sky)" d="M0 0h760v460H0z" />
    <circle cx="464" cy="168" r="87" fill="#fff5c8" opacity=".35" />
    <circle cx="464" cy="168" r="67" fill="#fff0bb" />
    <g opacity=".62" fill="#fff8df">
      <path d="M49 139q14-15 32-12 10-18 37-14 12-29 50-27 37 1 43 27 29-7 35 9 25-3 42 10z" />
      <path
        d="M337 81q11-7 24-6 6-20 33-18 22 1 22 14 20-6 27 5l19 3zM522 152q8-11 37-12 6-17 32-13 27-32 59-9 31-4 38 21h13l34 10z"
      />
    </g>
    <g stroke="#2f796a" stroke-width="2.5" stroke-linecap="round">
      <path d="M347 138q7-2 12 5 3-8 12-8M386 116q4-1 8 3 3-5 9-6M313 115q8 0 10 5 3-7 9-7" />
    </g>
    <path fill="#96cdb1" d="M0 224 85 190l68 14 111-53 97 83 60-33 48 22 96-34 41-36 154 53v108H0z" />
    <path fill="#74b5a1" d="m0 224 123-62 62 19 73 68 46-9 45 9 34-19 51 25 66-21 68-25 117-9 75 40v70H0z" />
    <path fill="#5ca48d" d="M0 185 79 147l46 65 38 7 50 41 42 8 20 26H0z" />
    <path d="M0 282h760v178H0z" fill="url(#sea)" />
    <path
      d="m181 295 220-2 49 3-96 2-12 7-67 3 122 2 21 6-161 2 73 6-21 9-117 1 29-13-60-6zM393 329l282-10-20 7-91 4-35 19-199 6 134-17zM257 383l155-9-51 15-122 5z"
      fill="#ecf2ca"
      opacity=".75"
    />
    <g transform="translate(548 260) scale(.78)"><use href="#ruin" /></g>
    <path d="m385 309 42-20 28-3 41-36 26 1 17-18 64 11 20-17 59-33 78-11v123l-122 21z" fill="#378876" />
    <path d="m419 297 39-25 32-6 14-17 29-2 16-14 45 4 20-9 31-14-22 35-68 10-19 17-69 4z" fill="#8bbb82" />
    <path d="m532 263 35-6-8 47 20 13-55-7 8-18z" fill="#ace4ce" />
    <path d="m541 263 9-2-5 45-9 2z" fill="#ebf9dc" />
    <path d="M0 274l74-40 62 9 59 51 76 34-119 27H0z" fill="#388778" />
    <path d="m0 231 65-11 28 34 50-4 52 44 43 20-113-21-78-7z" fill="#8dc385" />
    <g color="#307c69">
      <use
        v-for="n in 14"
        :key="'l' + n"
        href="#pine"
        :transform="
          'translate(' + (n * 14 - 25) + ' ' + (247 + n * 3.4) + ') scale(' + (0.36 + (n % 4) * 0.13) + ')'
        "
      />
      <use
        v-for="n in 12"
        :key="'r' + n"
        href="#pine"
        :transform="
          'translate(' + (606 + n * 14) + ' ' + (245 - n * 4) + ') scale(' + (0.55 + (n % 4) * 0.12) + ')'
        "
      />
    </g>
    <path d="M0 340l90-9 78 35 109-4 51 23L197 416 0 449z" fill="#70a969" />
    <path d="m0 327 123 45 116 6 79 14 35 23 47 1 110-42 58-5 122-76 70-3v170H0z" fill="url(#foothill)" />
    <path d="m0 381 79-24 129 35 65-4 129 51 84 4 88-49 117-21 69 34v53H0z" fill="#144e46" />
    <g color="#12544c">
      <use
        v-for="n in 12"
        :key="n"
        href="#pine"
        :transform="
          'translate(' + (n * 21 - 45) + ' ' + (346 + n * 6) + ') scale(' + (1 + (n % 5) * 0.29) + ')'
        "
      />
      <use
        v-for="n in 11"
        :key="'f' + n"
        href="#pine"
        :transform="
          'translate(' + (566 + n * 20) + ' ' + (405 - n * 7) + ') scale(' + (1 + (n % 5) * 0.34) + ')'
        "
      />
    </g>
    <g color="#0d463f">
      <use href="#pine" transform="translate(80 442) scale(3.6)" />
      <use href="#pine" transform="translate(710 456) scale(4.5)" />
      <use href="#pine" transform="translate(640 460) scale(2)" />
    </g>
    <g fill="#fbc17c">
      <path d="m480 124 2 6 6 2-6 2-2 6-2-6-6-2 6-2zM283 282l2 4 3 2-4 1-1 5-2-5-4-1 4-2z" />
      <circle v-for="i in 10" :key="i" :cx="567 + i * 18" :cy="410 + ((i * i * 7) % 44)" :r="(i % 3) + 1" />
    </g>
  </svg>
</template>
