SPD_RE='^TestSpd(Store|Link)$/^(wire|gzip|active|plain)$' SPD_ROUNDS=7 SPD_ONLY='store-wire,store-gzip,store-active,link-' SPD_MAX=1900
export SPD_RE SPD_ROUNDS SPD_ONLY SPD_MAX
. tests/e2e/zz_spd.sh
